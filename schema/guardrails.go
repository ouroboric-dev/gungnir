package schema

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Guardrails is a repo's guardrails.yaml (design §10): the paths whose change stops at guardrail-change.
type Guardrails struct {
	Version int           `yaml:"version"` // 1
	Guarded []GuardedPath `yaml:"guarded"`
	Suite   []SuiteEntry  `yaml:"suite,omitempty"` // the security suite, which must not shrink
}

// GuardedPath is one guarded glob and the reason shown to the person who approves a change to it.
type GuardedPath struct {
	Path string `yaml:"path"`
	Why  string `yaml:"why"`
}

// SuiteEntry names test files by glob, and the tests in them that count by a Go regexp.
type SuiteEntry struct {
	Path  string `yaml:"path"`
	Tests string `yaml:"tests"`
}

// Baseline is a level's baseline.yaml (design §9.2): data rules that every level below must keep.
type Baseline struct {
	Guarded []string   `yaml:"guarded"`
	Images  *ImageRule `yaml:"images,omitempty"`
}

// ImageRule is the image minimum age (RR-13).
type ImageRule struct {
	MinAgeDays int `yaml:"min_age_days"`
}

// GuardrailsFile is the name of a repo's guardrails file.
const GuardrailsFile = "guardrails.yaml"

// LoadGuardrails reads dir/guardrails.yaml. A missing file wraps fs.ErrNotExist.
func LoadGuardrails(dir string) (*Guardrails, error) {
	file := filepath.Join(dir, GuardrailsFile)
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var g Guardrails
	if err := parseYAML(file, "guardrails.schema.json", data, &g); err != nil {
		return nil, err
	}
	for i, e := range g.Guarded {
		if err := ValidGlob(e.Path); err != nil {
			return nil, fmt.Errorf("%s: guarded[%d] (%q): %w", file, i, e.Path, err)
		}
	}
	for i, e := range g.Suite {
		if err := ValidGlob(e.Path); err != nil {
			return nil, fmt.Errorf("%s: suite[%d] (%q): %w", file, i, e.Path, err)
		}
		if _, err := regexp.Compile(e.Tests); err != nil {
			return nil, fmt.Errorf("%s: suite[%d] (%q): tests is not a regexp: %w", file, i, e.Path, err)
		}
	}
	return &g, nil
}

// LoadBaseline reads a baseline.yaml.
func LoadBaseline(file string) (*Baseline, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var b Baseline
	if err := parseYAML(file, "baseline.schema.json", data, &b); err != nil {
		return nil, err
	}
	for i, p := range b.Guarded {
		if err := ValidGlob(p); err != nil {
			return nil, fmt.Errorf("%s: guarded[%d] (%q): %w", file, i, p, err)
		}
	}
	return &b, nil
}

// Match returns the first guarded entry whose glob matches p, which must be repo-relative and clean
// (see MatchGlob).
func (g *Guardrails) Match(p string) (GuardedPath, bool) {
	for _, e := range g.Guarded {
		if MatchGlob(e.Path, p) {
			return e, true
		}
	}
	return GuardedPath{}, false
}

// expandSegment expands the one {a,b,c} group of a segment into its alternatives. A segment with no
// group is its own only alternative. A { or } inside [...] is a plain character.
func expandSegment(seg string) ([]string, error) {
	open, end := -1, -1
	inClass := false
	for i := 0; i < len(seg); i++ {
		switch c := seg[i]; {
		case inClass:
			inClass = c != ']'
		case c == '[':
			inClass = true
		case c == '{':
			if open >= 0 {
				return nil, fmt.Errorf("segment %q: only one {a,b} group is allowed in a segment, and it may not nest", seg)
			}
			open = i
		case c == '}':
			if open < 0 || end >= 0 {
				return nil, fmt.Errorf("segment %q: } without {", seg)
			}
			end = i
		}
	}
	if open < 0 {
		return []string{seg}, nil
	}
	if end < 0 {
		return nil, fmt.Errorf("segment %q: a { group must close with }", seg)
	}
	var out []string
	for _, alt := range strings.Split(seg[open+1:end], ",") {
		if alt == "" {
			return nil, fmt.Errorf("segment %q: an empty alternative", seg)
		}
		out = append(out, seg[:open]+alt+seg[end+1:])
	}
	return out, nil
}

// ValidGlob reports why a pattern is not a glob of the dialect: segments split on /; *, ? and [...]
// match within one segment as path.Match does; a segment that is exactly ** matches zero or more
// segments, and ** inside a longer segment is refused; {a,b,c} inside a segment means any of the
// alternatives, not nested, and { and } are plain characters inside [...]; there are no \ escapes.
// No leading /, no ./, no .., no empty segment.
func ValidGlob(pattern string) error {
	if pattern == "" {
		return fmt.Errorf("glob is empty")
	}
	if strings.HasPrefix(pattern, "/") {
		return fmt.Errorf("glob %q: no leading /", pattern)
	}
	for _, seg := range strings.Split(pattern, "/") {
		switch seg {
		case "":
			return fmt.Errorf("glob %q: no empty segment", pattern)
		case ".", "..":
			return fmt.Errorf("glob %q: no %s segment", pattern, seg)
		}
		if strings.Contains(seg, "**") && seg != "**" {
			return fmt.Errorf("glob %q: ** must be a whole segment", pattern)
		}
		if strings.Contains(seg, `\`) {
			return fmt.Errorf("glob %q: no \\ escapes", pattern)
		}
		alts, err := expandSegment(seg)
		if err != nil {
			return fmt.Errorf("glob %q: %w", pattern, err)
		}
		for _, a := range alts {
			if _, err := path.Match(a, ""); err != nil {
				return fmt.Errorf("glob %q: segment %q: %w", pattern, a, err)
			}
		}
	}
	return nil
}

// MatchGlob reports whether a path matches the pattern (dialect: see ValidGlob). The path must be
// repo-relative and clean: no ./ or .., no leading /, no trailing /, no empty segment. An unclean path
// and an invalid pattern match nothing.
func MatchGlob(pattern, p string) bool {
	if ValidGlob(pattern) != nil || p == "" {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(p, "/"))
}

func matchSegments(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if matchSegments(pat[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	alts, _ := expandSegment(pat[0])
	for _, a := range alts {
		if ok, _ := path.Match(a, segs[0]); ok {
			return matchSegments(pat[1:], segs[1:])
		}
	}
	return false
}
