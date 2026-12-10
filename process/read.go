package process

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// The bounds of what a resolution reads from one library (spec §3.7). The files and bytes are the limits
// odin/internal/realm puts on a realm folder (defaultLimits: 5000 files, 64 MiB): keep the two copies equal. Odin's
// git reader bounds a library again on its side.
const (
	// MaxManifestBytes bounds library.yaml and each part's manifest (step.yaml, loop.yaml, graph.yaml).
	MaxManifestBytes = 1 << 20
	// MaxLibraryFiles bounds the files of the part folders a resolution reads from one library, library.yaml
	// included; a part's folder alone is bounded by it too. odin/internal/realm's defaultLimits.files.
	MaxLibraryFiles = 5000
	// MaxLibraryBytes bounds their bytes. odin/internal/realm's defaultLimits.bytes.
	MaxLibraryBytes = 64 << 20
)

// levelOrder is what a part of each level may reference (spec §3.1, design §5).
var levelOrder = map[schema.Level][]schema.Level{
	schema.LevelGraph: {schema.LevelGraph, schema.LevelLoop, schema.LevelStep},
	schema.LevelLoop:  {schema.LevelStep},
	schema.LevelStep:  nil,
}

var levelAllows = map[schema.Level]string{
	schema.LevelGraph: "graphs, loops and steps",
	schema.LevelLoop:  "steps",
	schema.LevelStep:  "nothing (its skills are names)",
}

// singular is the name of one part of the level: step, loop or graph.
func singular(lv schema.Level) string { return strings.TrimSuffix(string(lv), "s") }

// library is a library of the request as the resolution reads it: its manifest, and what it has read of it.
type library struct {
	Library
	name         string
	manifest     *schema.Library
	files, bytes int64
}

type partKey struct {
	ref   schema.Ref
	level schema.Level
}

// part is a part the resolution read: its folder's files and its parsed manifest (one of step, loop, graph).
type part struct {
	ref     schema.Ref
	level   schema.Level
	lib     *library
	files   map[string][]byte // every file of the part's folder, by its path in the folder
	version string
	sha256  string // schema.HashTree of the folder
	step    *schema.Step
	loop    *schema.Loop
	graph   *schema.GraphPart
}

func (p *part) String() string { return singular(p.level) + " " + p.ref.String() }

func (p *part) dir() string { return path.Join(string(p.level), p.ref.Part) }

// reader reads the libraries of a request, each part once.
type reader struct {
	req   Request
	libs  map[string]*library
	parts map[partKey]*part
}

func newReader(req Request) *reader {
	return &reader{req: req, libs: map[string]*library{}, parts: map[partKey]*part{}}
}

// part reads the part ref of level lv, which from references; from is nil for the graph the request runs. It
// refuses a reference against the level order, a missing library or part, and a part whose folder is not regular
// files within the limits.
func (r *reader) part(from *part, ref schema.Ref, lv schema.Level) (*part, error) {
	if from != nil && !slices.Contains(levelOrder[from.level], lv) {
		return nil, levelOrderError(from, ref, lv)
	}
	if p, ok := r.parts[partKey{ref, lv}]; ok {
		return p, nil
	}
	lib, err := r.library(ref.Library)
	if err != nil {
		return nil, err
	}
	p := &part{ref: ref, level: lv, lib: lib}
	st, err := fs.Lstat(lib.FS, p.dir())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, r.missing(from, lib, ref, lv)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", p, err)
	case !lib.manifest.Holds(lv):
		return nil, levelNotListed(lib, ref, lv)
	case st.Mode()&fs.ModeSymlink != 0:
		return nil, fmt.Errorf("%s: %s is a symlink; a part holds its own files and folders, and a link could lead out of it", p, p.dir())
	case !st.IsDir():
		return nil, fmt.Errorf("%s: %s is not a folder", p, p.dir())
	}
	if p.files, err = r.readFolder(lib, p.dir(), schema.ManifestFile(lv)); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if err := p.parse(); err != nil {
		return nil, err
	}
	if p.sha256, err = schema.HashTree(lib.FS, p.dir()); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	r.parts[partKey{ref, lv}] = p
	return p, nil
}

// parse parses the part's manifest and checks that it names the part as its folder does.
func (p *part) parse() error {
	manifest := schema.ManifestFile(p.level)
	data, ok := p.files[manifest]
	if !ok {
		return fmt.Errorf("%s: its folder %s has no %s", p, p.dir(), manifest)
	}
	file := path.Join(p.ref.Library, p.dir(), manifest)
	var name string
	var err error
	switch p.level {
	case schema.LevelStep:
		if p.step, err = schema.ParseStep(file, data); err == nil {
			name, p.version = p.step.Name, p.step.Version
		}
	case schema.LevelLoop:
		if p.loop, err = schema.ParseLoop(file, data); err == nil {
			name, p.version = p.loop.Name, p.loop.Version
		}
	case schema.LevelGraph:
		if p.graph, err = schema.ParseGraphPart(file, data); err == nil {
			name, p.version = p.graph.Name, p.graph.Version
		}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	if name != p.ref.Part {
		return fmt.Errorf("%s: %s names the %s %s; a part's name is its folder's", p, manifest, singular(p.level), name)
	}
	return nil
}

// missing explains why the folder of ref at level lv is not there: the part is of another level (against the level
// order, or under the wrong key), the library lists no such level, or it has no such part.
func (r *reader) missing(from *part, lib *library, ref schema.Ref, lv schema.Level) error {
	for _, other := range []schema.Level{schema.LevelStep, schema.LevelLoop, schema.LevelGraph} {
		if other == lv {
			continue
		}
		if st, err := fs.Lstat(lib.FS, path.Join(string(other), ref.Part)); err != nil || !st.IsDir() {
			continue
		}
		switch {
		case from == nil:
			return fmt.Errorf("%s is a %s, not a graph: ygg run runs a graph", ref, singular(other))
		case !slices.Contains(levelOrder[from.level], other):
			return levelOrderError(from, ref, other)
		}
		return fmt.Errorf("%s is a %s, not a %s: write %s: %s", ref, singular(other), singular(lv), singular(other), ref)
	}
	if !lib.manifest.Holds(lv) {
		return levelNotListed(lib, ref, lv)
	}
	return fmt.Errorf("library %s has no %s %s: there is no folder %s", lib.name, singular(lv), ref.Part, path.Join(string(lv), ref.Part))
}

func levelOrderError(from *part, ref schema.Ref, lv schema.Level) error {
	return fmt.Errorf("%s (%s) references %s, a %s: a %s may reference only %s",
		from.ref, from.level, ref, singular(lv), singular(from.level), levelAllows[from.level])
}

func levelNotListed(lib *library, ref schema.Ref, lv schema.Level) error {
	levels := make([]string, len(lib.manifest.Levels))
	for i, l := range lib.manifest.Levels {
		levels[i] = string(l)
	}
	return fmt.Errorf("library %s lists no %s (its levels: %s), so %s is no %s", lib.name, lv, strings.Join(levels, ", "), ref, singular(lv))
}

// library returns the request's library of the name, its library.yaml read and checked.
func (r *reader) library(name string) (*library, error) {
	if l, ok := r.libs[name]; ok {
		return l, nil
	}
	given, ok := r.req.Libraries[name]
	if !ok {
		return nil, fmt.Errorf("library %s is not one of the run's libraries (%s)", name, strings.Join(slices.Sorted(maps.Keys(r.req.Libraries)), ", "))
	}
	if given.FS == nil {
		return nil, fmt.Errorf("library %s has no files", name)
	}
	lib := &library{Library: given, name: name}
	st, err := fs.Lstat(lib.FS, schema.LibraryFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("library %s has no %s", name, schema.LibraryFile)
	case err != nil:
		return nil, fmt.Errorf("library %s: %w", name, err)
	case !st.Mode().IsRegular():
		return nil, fmt.Errorf("library %s: %s is %s, not a regular file", name, schema.LibraryFile, st.Mode().Type())
	}
	data, err := lib.read(schema.LibraryFile, st.Size(), MaxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("library %s: %w", name, err)
	}
	if lib.manifest, err = schema.ParseLibrary(path.Join(name, schema.LibraryFile), data); err != nil {
		return nil, fmt.Errorf("library %s: %w", name, err)
	}
	if lib.manifest.Name != name {
		return nil, fmt.Errorf("library %s: its %s names the library %s", name, schema.LibraryFile, lib.manifest.Name)
	}
	r.libs[name] = lib
	return lib, nil
}

// readFolder reads every file of a part's folder, as schema.HashTree walks it: a symbolic link or a file that is
// not regular is refused, and a .git folder directly in it is skipped. Each file counts against the library's
// limits, and the manifest against MaxManifestBytes.
func (r *reader) readFolder(lib *library, dir, manifest string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(lib.FS, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel := p[len(dir)+1:]
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s is a symlink; a part holds its own files and folders, and a link could lead out of it", p)
		case d.IsDir():
			if rel == ".git" {
				return fs.SkipDir
			}
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is %s, not a regular file", p, d.Type())
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		most := int64(MaxLibraryBytes)
		if rel == manifest {
			most = MaxManifestBytes
		}
		b, err := lib.read(p, info.Size(), most)
		if err != nil {
			return err
		}
		files[rel] = b
		return nil
	})
	return files, err
}

// read reads one file of the library, of the size its entry gives, which may hold at most most bytes, and counts it
// against the library's limits. It reads no more than the limits allow, whatever the size given.
func (l *library) read(name string, size, most int64) ([]byte, error) {
	l.files++
	if l.files > MaxLibraryFiles {
		return nil, fmt.Errorf("library %s: the parts read from it hold more than %d files; a library is a few hundred small ones", l.name, MaxLibraryFiles)
	}
	left := int64(MaxLibraryBytes) - l.bytes
	if size > most && most <= left {
		return nil, fmt.Errorf("%s holds more than %d bytes, the most a manifest may hold", name, most)
	}
	if size > left {
		return nil, fmt.Errorf("library %s: the parts read from it hold more than %d bytes; a library is text and small", l.name, MaxLibraryBytes)
	}
	f, err := l.FS.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, min(most, left)+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > min(most, left) {
		return nil, fmt.Errorf("%s holds more than its entry says (%d bytes): it changed while it was read", name, size)
	}
	l.bytes += int64(len(b))
	return b, nil
}

// prompt returns the bytes of a prompt file the part's manifest names, and the path the process pack holds it at:
// parts/<library>/<level>/<part>/<file>.
func (p *part) prompt(file string) (string, []byte, error) {
	rel := path.Clean(file)
	b, ok := p.files[rel]
	if !ok || !fs.ValidPath(rel) {
		return "", nil, fmt.Errorf("prompt %s is not a file of %s", file, path.Join(p.ref.Library, p.dir()))
	}
	return path.Join("parts", p.ref.Library, string(p.level), p.ref.Part, rel), b, nil
}
