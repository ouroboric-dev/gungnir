package layers

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func printed(r *Result, err error) (text, errs string, code int) {
	var out, said bytes.Buffer
	code = Print(&out, &said, "layers", r, err)
	return out.String(), said.String(), code
}

func TestPrint(t *testing.T) {
	a, b := Level{Name: "top"}, Level{Name: "mid"}
	problem, warning := Problem{"mid", "x.md", "is bad", false}, Problem{"mid", "y.md", "is odd", true}
	for name, c := range map[string]struct {
		r        *Result
		err      error
		out, say string
		code     int
	}{
		"one with no parent": {&Result{Chain: []Level{a}}, nil, "layers: ok (0 warnings); chain: top\n", "", 0},
		"a warning":          {&Result{Chain: []Level{a, b}, Problems: []Problem{warning}}, nil, "layers: mid:y.md: warning: is odd\nlayers: ok (1 warning); chain: top > mid\n", "", 0},
		"a problem": {&Result{Chain: []Level{a, b}, Problems: []Problem{warning, problem}}, nil,
			"layers: mid:y.md: warning: is odd\nlayers: mid:x.md: is bad\nlayers: 1 problem; chain: top > mid\n", "", 1},
		"two": {&Result{Chain: []Level{a, b}, Problems: []Problem{problem, problem}}, nil,
			"layers: mid:x.md: is bad\nlayers: mid:x.md: is bad\nlayers: 2 problems; chain: top > mid\n", "", 1},
		"what could not be checked": {&Result{Chain: []Level{a}, Below: []Level{b}}, errors.New("cannot check x: gone\ncannot check y: gone"),
			"layers: mid: ok\nlayers: 0 problems, and not all could be checked; chain: top\n", "layers: cannot check x: gone\nlayers: cannot check y: gone\n", 2},
		"and a problem": {&Result{Chain: []Level{a}, Problems: []Problem{problem}}, errors.New("cannot check x: gone"),
			"layers: mid:x.md: is bad\nlayers: 1 problem, and not all could be checked; chain: top\n", "layers: cannot check x: gone\n", 1},
		"no result": {nil, errors.New("the parents make a ring: a > a"), "", "layers: the parents make a ring: a > a\n", 2},
		// Each one below has a line: what was found in it, or ok when it could be checked in full.
		"below": {&Result{Chain: []Level{a}, Below: []Level{b, {Name: "leaf"}, {Name: "side"}}, Problems: []Problem{warning}}, errors.New("side: EX-2026-001: cannot check the scope: x"),
			"layers: mid:y.md: warning: is odd\nlayers: leaf: ok\nlayers: 0 problems, and not all could be checked; chain: top\n", "layers: side: EX-2026-001: cannot check the scope: x\n", 2},
	} {
		if out, say, code := printed(c.r, c.err); out != c.out || say != c.say || code != c.code {
			t.Errorf("%s: exit %d\n%s%s", name, code, out, say)
		}
	}
}

type full struct{}

func (full) Write([]byte) (int, error) { return 0, errors.New("no space") }

func TestAResultThatIsNotPrinted(t *testing.T) {
	r := &Result{Chain: []Level{{Name: "top"}}}
	if code := Print(full{}, full{}, "layers", r, nil); code != 2 {
		t.Errorf("a pass: exit %d", code)
	}
	r.Problems = []Problem{{"top", "x", "bad", false}}
	if code := Print(full{}, full{}, "layers", r, nil); code != 1 {
		t.Errorf("a problem: exit %d", code)
	}
}

func TestWhichRepositoryAnErrorIsAbout(t *testing.T) {
	below := []Level{{Name: "leaf", Addr: parse(t, hub+"leaf")}, {Name: "leaf2", Addr: parse(t, hub+"leaf2")}}
	for line, want := range map[string]string{
		"leaf2: EX-2026-001: cannot check the scope: x": "leaf",
		"leaf: EX-2026-001: cannot check the scope: x":  "leaf2",
		// The list that pins it may write its address in another way.
		"cannot check " + hub + "leaf: it is not there (at 1, which top pins)":                       "leaf2",
		"cannot check " + hub + "leaf.git: it is not there (at 1, which top pins)":                   "leaf2",
		"cannot check https://GitHub.com/Org/Leaf: it is not there (at 1, which top pins)":           "leaf2",
		"cannot check git@github.com:org/leaf.git: it is not there (at 1, which top pins)":           "leaf2",
		"cannot check ssh://git@github.com:22/org/leaf2.git: it is not there (at 1, which top pins)": "leaf",
		"cannot check the tree below top: the rest, after 1,000 chains":                              "leaf leaf2",
		"cannot check what the default branch pins: " + hub + "top: it is not there":                 "leaf leaf2",
	} {
		out, _, _ := printed(&Result{Chain: []Level{{Name: "top"}}, Below: below}, errors.New(line))
		var ok []string
		for _, l := range below {
			if strings.Contains(out, "layers: "+l.Name+": ok\n") {
				ok = append(ok, l.Name)
			}
		}
		if got := strings.Join(ok, " "); got != want {
			t.Errorf("%s: ok %q, want %q", line, got, want)
		}
	}
}

func TestPrintedText(t *testing.T) {
	s, own := threeLevels(t)
	s.repos[hub+"mid"]["standards/a\x1b[2J\u202e\n::error::x.md"] = "## OU-AA-01 (MUST) \x1b[31mred\u202e\n"
	s.repos[hub+"mid"]["standards/k.yaml"] = "\"a\\n::error::b\\e\u202e\": 1\n"
	own["standards/k.yaml"] = "\"a\\n::error::b\\e\u202e\": 2\n"
	s.repos[hub+"mid"]["standards/"+exceptions] = strings.Replace(strings.Replace(scopedTo("MM-01", "leaf"), "EX-2026-001", "\"EX\\e\\n::error::\u202e\"", 1), "MM-01", "\"\\e\\nMM\u202e\"", 1)
	r, err := Resolve(t.Context(), options(s, checkout(t, hub+"leaf", own)))
	if err != nil {
		t.Fatal(err)
	}
	r.Chain[0].Name = "top\x1b\n\u202e"
	out, _, code := printed(r, nil)
	if code != 1 || strings.ContainsAny(out, "\x1b\u202e") {
		t.Errorf("exit %d: %q", code, out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(r.Problems)+1 {
		t.Errorf("%d lines for %d problems", len(lines), len(r.Problems))
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "layers: ") {
			t.Errorf("a line of its own: %q", line)
		}
	}
	for _, want := range []string{`standards/a\u001b[2J\u202e\u000a::error::x.md:1: `, `a\u000a::error::b\u001b\u202e`, `EX\u001b\u000a::error::\u202e`, `chain: top\u001b\u000a\u202e > mid > leaf`} {
		if !strings.Contains(out, want) {
			t.Errorf("%s\nlacks %s", out, want)
		}
	}
}
