package schema

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ProcessPart is a part the resolution read.
type ProcessPart struct {
	Ref     string `json:"ref"`
	Level   Level  `json:"level"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	SHA256  string `json:"sha256"`
}

// ProcessParam is a parameter of a use, with the value used and the layer it came from: run, factory, graph or part.
type ProcessParam struct {
	Path  string `json:"path"`
	Value any    `json:"value"`
	Layer string `json:"layer"`
}

// Process is process.json (ygg.process/v1): which parts at which commits, which parameter values from which layer,
// the hashes of the flat graph and of the skills, and the fingerprint of the process by its content.
type Process struct {
	Schema       string              `json:"schema"`
	Graph        string              `json:"graph"`
	Version      string              `json:"version"`
	Local        bool                `json:"local"`
	Parts        []ProcessPart       `json:"parts"`
	Params       []ProcessParam      `json:"params"`
	Sources      map[string][]string `json:"sources"`
	FlatSHA256   string              `json:"flat_sha256"`
	SkillsSHA256 string              `json:"skills_sha256"`
	Fingerprint  string              `json:"fingerprint"`
}

// processValue writes a parameter value as canonical JSON: an integer (of any Go or decoded JSON number type that
// holds one), a string, a boolean or a list of strings; a duration as its string form.
func processValue(v any) string {
	switch x := v.(type) {
	case time.Duration:
		v = x.String()
	case float64:
		if x == float64(int64(x)) {
			v = int64(x)
		}
	case []any:
		list := make([]string, len(x))
		for i, e := range x {
			list[i], _ = e.(string)
		}
		v = list
	case nil:
		v = []string(nil)
	}
	if l, ok := v.([]string); ok && l == nil {
		v = []string{}
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// ProcessFingerprint is the SHA-256 of the process by its content (spec §3.8): the lines "part <level> <ref>
// <sha256>" sorted, "param <path> <value as canonical JSON>" sorted, "flat <flat_sha256>", then "skills
// <skills_sha256>", each ended by a newline. It holds no commit, version or layer, so runs of the same process,
// read at other commits or set from other layers, have the same fingerprint.
func ProcessFingerprint(p Process) string {
	var parts, params []string
	for _, x := range p.Parts {
		parts = append(parts, fmt.Sprintf("part %s %s %s", x.Level, x.Ref, x.SHA256))
	}
	for _, x := range p.Params {
		params = append(params, fmt.Sprintf("param %s %s", x.Path, processValue(x.Value)))
	}
	sort.Strings(parts)
	sort.Strings(params)
	lines := append(parts, params...)
	lines = append(lines, "flat "+p.FlatSHA256, "skills "+p.SkillsSHA256)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n") + "\n"))
	return hex.EncodeToString(sum[:])
}

// Check refuses what the schema cannot say: parts sorted by (ref, level) and params sorted by path, each with no repeat (the same ref may recur at another level), a
// commit for every part unless the record is local, and a fingerprint that is the one of the content.
func (p *Process) Check() error {
	for i, x := range p.Parts {
		if i > 0 {
			prev := p.Parts[i-1]
			if prev.Ref == x.Ref && prev.Level == x.Level {
				return fmt.Errorf("part %s is listed twice at level %s", x.Ref, x.Level)
			}
			if prev.Ref > x.Ref || (prev.Ref == x.Ref && prev.Level > x.Level) {
				return fmt.Errorf("parts must be sorted by ref, then level: %s %s follows %s %s", x.Ref, x.Level, prev.Ref, prev.Level)
			}
		}
		if x.Commit == "" && !p.Local {
			return fmt.Errorf("part %s has no commit, and the record is not local", x.Ref)
		}
	}
	for i, x := range p.Params {
		if i > 0 && p.Params[i-1].Path >= x.Path {
			return fmt.Errorf("params must be sorted by path, each once: %q follows %q", x.Path, p.Params[i-1].Path)
		}
	}
	if want := ProcessFingerprint(*p); p.Fingerprint != want {
		return fmt.Errorf("the fingerprint is %s; the content gives %s", p.Fingerprint, want)
	}
	return nil
}
