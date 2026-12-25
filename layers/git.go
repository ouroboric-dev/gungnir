package layers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Source reads one repository. The tests of the checks have one in memory.
type Source interface {
	// Read reads a commit, or the head of the default branch when commit is "". An error starts with the address and is
	// one line.
	Read(ctx context.Context, a schema.Address, commit string) (Level, error)
}

const (
	mostFiles    = 1000     // that the check reads
	mostBytes    = 10 << 20 // of one fetch, of a list of names, and of the files together
	longestPath  = 4096     // bytes; more is no path on Linux
	commandLimit = time.Minute
)

// gitSource reads repositories with git, each into a folder of its own that is removed at once. Nothing is checked out:
// the files are read as git objects.
type gitSource struct {
	timeout time.Duration // of each git command
	blocks  int           // the limit on the size of a file that git writes, as sh counts: 512 bytes, or 1,024 in some
}

func newGitSource() *gitSource { return &gitSource{timeout: commandLimit, blocks: mostBytes / 512} }

var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (s *gitSource) Read(ctx context.Context, a schema.Address, commit string) (level Level, err error) {
	defer func() {
		if err != nil { // a host's own words may stand in it
			level, err = Level{}, errors.New(onOneLine(a.String()+": "+err.Error()))
		}
	}()
	dir, err := os.MkdirTemp("", "gungnir-layer-")
	if err != nil {
		return Level{}, err
	}
	defer func() {
		left := os.RemoveAll(dir)
		for try := 0; left != nil && try < 50; try++ { // a child of git that was stopped may still write its last
			time.Sleep(10 * time.Millisecond)
			left = os.RemoveAll(dir)
		}
		if err == nil {
			err = left
		}
	}()
	return s.read(ctx, dir, a, commit)
}

// read is Read in a folder that stays.
func (s *gitSource) read(ctx context.Context, dir string, a schema.Address, commit string) (Level, error) {
	level := Level{Name: a.Name(), Addr: a, Files: Files{}}
	what := commit
	if what == "" {
		what = "HEAD"
	} else if !commitID.MatchString(commit) {
		return level, fmt.Errorf("%q is not the ID of a commit", commit)
	}
	if _, err := s.local(ctx, dir, "", "init", "-q", "--bare", "--template=", "--object-format=sha1"); err != nil {
		return level, err
	}
	if err := s.fetch(ctx, dir, a, what); err != nil {
		return level, err
	}
	id, err := s.local(ctx, dir, "", "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return level, err
	}
	level.At = strings.TrimSpace(string(id))
	if commit != "" && level.At != commit {
		return level, fmt.Errorf("%s is not the ID of a commit", commit)
	}

	top, err := s.local(ctx, dir, "", "ls-tree", "-z", level.At)
	if err != nil {
		return level, err
	}
	names, err := s.local(ctx, dir, "", append([]string{"ls-tree", "-r", "-z", level.At, "--"}, atTop...)...)
	if err != nil {
		return level, err
	}
	blobs, err := level.list(string(top), string(names))
	if err != nil || len(blobs) == 0 {
		return level, err
	}
	if len(blobs) > mostFiles {
		return level, errors.New("holds more than 1,000 files that the check reads")
	}

	paths := sortedKeys(blobs)
	var ids []string
	for _, path := range paths {
		ids = append(ids, blobs[path])
	}
	slices.Sort(ids)
	ids = slices.Compact(ids) // two files may be one object
	if err := s.fetch(ctx, dir, a, ids...); err != nil {
		return level, err
	}
	objects, err := s.objects(ctx, dir, ids, paths, blobs)
	if err != nil {
		return level, err
	}
	for _, path := range paths {
		level.Files[path] = objects[blobs[path]]
	}
	return level, nil
}

// list takes the names of a commit: those at its top, and every one where the check reads. It returns the object of each
// file that the check reads, by path. All else becomes an Odd, as readTree makes them. git lists no folder, so a folder
// is found from what stands below it.
func (l *Level) list(top, names string) (map[string]string, error) {
	blobs := map[string]string{}
	seen := map[string]bool{}
	odd := func(path string, what What) {
		if !seen[path] {
			seen[path] = true
			l.Odd = append(l.Odd, Odd{Path: path, What: what})
		}
	}
	// git stops to look for a path where it should have come, so a tree that is not in order hides one from it. In a
	// tree a folder comes where its name with a slash would.
	there := map[string]bool{}
	last := ""
	for entry := range strings.SplitSeq(strings.TrimSuffix(top, "\x00"), "\x00") {
		info, path, ok := strings.Cut(entry, "\t")
		if !ok { // an empty tree
			continue
		}
		place := path
		if strings.HasPrefix(info, "040000 ") {
			place += "/"
		}
		if there[path] || strings.Contains(path, "/") || place <= last {
			return nil, fmt.Errorf("the folder at its top is damaged: %q holds a slash, is there twice or is out of order", path)
		}
		there[path], last = true, place
		if isNearTop(path) {
			odd(path, OtherName)
		}
	}
	for entry := range strings.SplitSeq(names, "\x00") {
		info, path, ok := strings.Cut(entry, "\t")
		if !ok { // the end
			continue
		}
		if len(path) > longestPath {
			return nil, errors.New("holds a path of more than 4,096 bytes")
		}
		folders := 0
		whole := false // a folder above the path says all that there is to say
		for i, c := range path {
			if c != '/' {
				continue
			}
			folders++
			switch folder := path[:i]; {
			case folders <= 2 && sameName(folder) == misplaced: // which has two parts
				odd(folder, OtherName)
				whole = true
			case isRead(folder):
				odd(folder, Folder)
				whole = whole || folder == gitmodules || folder == lintConfig
			}
		}
		fields := strings.Fields(info) // mode, type and object
		switch {
		case whole:
		case sameName(path) == misplaced:
			odd(path, OtherName)
		case len(fields) != 3:
			return nil, fmt.Errorf("git lists %q in a form that is not known", entry)
		case fields[0] == "120000":
			odd(path, Link)
		case fields[0] == "160000":
			odd(path, Submodule)
		case !isRead(path):
			odd(path, PlainFile)
		case blobs[path] != "":
			return nil, fmt.Errorf("holds %s twice", path)
		default:
			blobs[path] = fields[2]
		}
	}
	return blobs, nil
}

// objects reads the files, after their sizes: a small pack may hold a very large file.
func (s *gitSource) objects(ctx context.Context, dir string, ids, paths []string, blobs map[string]string) (map[string][]byte, error) {
	wanted := strings.Join(ids, "\n") + "\n"
	out, err := s.local(ctx, dir, wanted, "cat-file", "--batch-check")
	if err != nil {
		return nil, err
	}
	sizes := map[string]int{}
	for line := range strings.Lines(string(out)) {
		if fields := strings.Fields(line); len(fields) == 3 && fields[1] == "blob" {
			if sizes[fields[0]], err = strconv.Atoi(fields[2]); err != nil {
				return nil, err
			}
		}
	}
	all := 0
	for _, path := range paths {
		size, ok := sizes[blobs[path]]
		if !ok {
			return nil, fmt.Errorf("the host did not send %s", path)
		}
		if size > largest {
			return nil, fmt.Errorf("%s is larger than 1 MiB", path)
		}
		if all += size; all > mostBytes {
			return nil, errors.New("its files are larger than 10 MiB together")
		}
	}
	if out, err = s.git(ctx, dir, wanted, 2*mostBytes, true, "cat-file", "--batch"); err != nil {
		return nil, err
	}
	objects := map[string][]byte{}
	for _, id := range ids { // a line with the ID, the type and the size, the bytes, and a line end
		head, rest, _ := bytes.Cut(out, []byte("\n"))
		size := sizes[id]
		if string(head) != fmt.Sprintf("%s blob %d", id, size) || len(rest) < size+1 {
			return nil, fmt.Errorf("git gives the object %s in a form that is not known", id)
		}
		objects[id], out = rest[:size:size], rest[size+1:]
	}
	return objects, nil
}

// fetch fetches a commit without its files, or files by their IDs. It is the one call with the operator's git settings.
func (s *gitSource) fetch(ctx context.Context, dir string, a schema.Address, what ...string) error {
	_, err := s.git(ctx, dir, "", 0, false, append([]string{"fetch", "--quiet", "--depth", "1", "--filter=blob:none", "--no-tags", "--no-recurse-submodules",
		"--", a.String()}, what...)...)
	// The limit of the shell stops git in the middle of a file. Where sh counts in larger units, the size alone tells.
	tooLarge := false
	walked := filepath.WalkDir(filepath.Join(dir, "git", "objects"), func(_ string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		info, infoErr := d.Info()
		if infoErr == nil && (info.Size() > mostBytes || err != nil && info.Size() == mostBytes) {
			tooLarge = true
		}
		return infoErr
	})
	if tooLarge && ctx.Err() == nil {
		return errors.New("a fetch of more than 10 MiB")
	}
	if err != nil {
		return err
	}
	return walked
}

// local runs git on what was fetched, with no setting of the operator and no way to fetch more.
func (s *gitSource) local(ctx context.Context, dir, in string, args ...string) ([]byte, error) {
	return s.git(ctx, dir, in, mostBytes, true, args...)
}

// git runs one git command on the repository in dir, in a session of its own, so that what it starts ends with it.
func (s *gitSource) git(ctx context.Context, dir, in string, most int, local bool, args ...string) ([]byte, error) {
	limited, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	cmd := exec.CommandContext(limited, "sh", append([]string{"-c", `ulimit -f "$1" || exit 125; shift; exec git "$@"`, "sh", strconv.Itoa(s.blocks),
		"--git-dir=" + filepath.Join(dir, "git"),
		"-c", "core.hooksPath=/dev/null",
		"-c", "protocol.version=2", // an older one gives no file by its ID
		"-c", "fetch.unpackLimit=1", "-c", "transfer.unpackLimit=1", // one pack for each fetch, which the limit then holds for
		"-c", "core.bigFileThreshold=1m", // a larger file is never whole in git's memory
		"-c", "http.postBuffer=1m", // git's own size; it takes the whole buffer at once, under the limit on memory below
		"-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...) // nothing goes on in the background
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_ALLOC_LIMIT=64m") // of memory for one object: a small pack may hold a commit with a very long message
	if local {
		// A git with no GIT_NO_LAZY_FETCH finds no transport that it may use.
		cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second // for a child that holds git's output
	cmd.Stdin = strings.NewReader(in)
	out := &capped{most: most}
	if local {
		cmd.Stdout = out
	}
	// A file and no pipe: a connection that ssh keeps open for later would hold a pipe open too.
	words, err := os.Create(filepath.Join(dir, "words"))
	if err != nil {
		return nil, err
	}
	defer words.Close()
	cmd.Stderr = words

	err = cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // what git left running, if anything
	}
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case limited.Err() != nil:
		return nil, fmt.Errorf("git did not end within %s", s.timeout)
	case out.over:
		return nil, errors.New("the list of its files is larger than 10 MiB")
	case err != nil:
		return nil, fmt.Errorf("git %s: %s", args[0], failure(words, err))
	}
	return out.text.Bytes(), nil
}

// capped keeps what a command prints, and stops the command at more than the most bytes.
type capped struct {
	text bytes.Buffer
	most int
	over bool
}

func (c *capped) Write(b []byte) (int, error) {
	if c.text.Len()+len(b) > c.most {
		c.over = true
		return 0, errors.New("too much")
	}
	return c.text.Write(b)
}

// failure is the line that says what failed: git's own, else the last one, such as that of sh when there is no git, else
// err. A line that the host sent starts with "remote: ".
func failure(words io.ReaderAt, err error) string {
	text := make([]byte, 64<<10)
	n, _ := words.ReadAt(text, 0)
	lines := strings.Split(strings.TrimSpace(string(text[:n])), "\n")
	for _, start := range []string{"fatal: ", "error: "} {
		for _, line := range lines {
			if line, ok := strings.CutPrefix(line, start); ok {
				return line
			}
		}
	}
	if last := lines[len(lines)-1]; last != "" {
		return last
	}
	return err.Error()
}
