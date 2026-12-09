package schema

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ouroboric-dev/gungnir"
)

// Level is one level of a process library's parts.
type Level string

const (
	LevelStep  Level = "steps"
	LevelLoop  Level = "loops"
	LevelGraph Level = "graphs"
)

// LibraryFile is the manifest of a library, at the root of its folder.
const LibraryFile = "library.yaml"

// Library is a library.yaml: the name of the library and the levels of parts it holds.
type Library struct {
	Name   string  `yaml:"name"`
	Levels []Level `yaml:"levels"`
}

// ParseLibrary parses library.yaml strictly against library.schema.json.
func ParseLibrary(file string, data []byte) (*Library, error) {
	var l Library
	if err := parseYAML(file, "library.schema.json", data, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// Holds reports whether the library lists the level.
func (l *Library) Holds(lv Level) bool {
	for _, have := range l.Levels {
		if have == lv {
			return true
		}
	}
	return false
}

// ManifestFile is the manifest of a part of the level: step.yaml, loop.yaml or graph.yaml.
func ManifestFile(lv Level) string {
	switch lv {
	case LevelStep:
		return "step.yaml"
	case LevelLoop:
		return "loop.yaml"
	case LevelGraph:
		return "graph.yaml"
	}
	return ""
}

var partName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Ref is a reference to a part: <library>/<part>.
type Ref struct{ Library, Part string }

// ParseRef reads "<library>/<part>". The library is a realm-style name; the part name is lower case words and
// digits joined by dashes and holds no "--", which is reserved for includes.
func ParseRef(s string) (Ref, error) {
	lib, part, ok := strings.Cut(s, "/")
	switch {
	case !ok || strings.Contains(part, "/"):
		return Ref{}, fmt.Errorf("%q is not a part reference: write <library>/<part>", s)
	case !gungnir.ValidRealm(lib):
		return Ref{}, fmt.Errorf("%q is not a part reference: the library %q is not a library name (lower case words joined by dashes)", s, lib)
	case !partName.MatchString(part):
		return Ref{}, fmt.Errorf("%q is not a part reference: the part %q must match %s", s, part, partName)
	case strings.Contains(part, "--"):
		return Ref{}, fmt.Errorf("%q is not a part reference: the part name %q holds %q, which is reserved for includes", s, part, "--")
	}
	return Ref{Library: lib, Part: part}, nil
}

func (r Ref) String() string { return r.Library + "/" + r.Part }
