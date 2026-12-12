package schema

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchGlob(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{
		{"internal/{gate,ledger}/**", "internal/gate/store.go", true},
		{"internal/{gate,ledger}/**", "internal/gates.go", false},
		{".github/workflows/**", ".github/workflows/ci.yml", true},
		{"**/graph.yaml", "graph.yaml", true},
		{"**/graph.yaml", "graphs/software/graph.yaml", true},
		{"sandbox*.go", "sandbox_test.go", true},
		{"sandbox*.go", "x/sandbox.go", false},
		{"products/yggdrasil", "products/yggdrasil", true},
		{"products/yggdrasil", "products/yggdrasil/odin", false},
		{"internal/engine/*_test.go", "internal/engine/a/b_test.go", false},
		{"a/**", "a", true},
		{"a/**/b", "a/b", true},
		{"a/**/b", "a/x/y/b", true},
		{"a/b", "./a/b", false},
		{"a/b", "/a/b", false},
		{"a/b", "a/b/", false},
		{"a/**", "a/b/", false},
		{"a/[{]x", "a/{x", true},
	} {
		if got := MatchGlob(c.pattern, c.path); got != c.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestValidGlob(t *testing.T) {
	for _, bad := range []string{"", "/abs", "./x", "a/../b", "a//b", "a/", "a/{b", "{a,{b}}", "[", "a}", "a/{}", "internal/**.go", "a**", "**_test.go", `a\*`} {
		if err := ValidGlob(bad); err == nil {
			t.Errorf("ValidGlob(%q) = nil, want an error", bad)
		}
	}
	for _, ok := range []string{
		"standards/**", "products/yggdrasil", "umbrella.yaml", ".gitmodules", "go.work", "gate.go", "sandbox*.go",
		"schema/**", "sandbox/**", "checks/**", "scan/**", "*/graph.yaml", "devcontainer/checks/**",
		"devcontainer/Containerfile", "internal/{gate,ledger,lock}/**", "**/graph.yaml", "a/[a-c]?.go", "a/[{]x",
	} {
		if err := ValidGlob(ok); err != nil {
			t.Errorf("ValidGlob(%q) = %v", ok, err)
		}
	}
}

func writeGuardrails(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "guardrails.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadGuardrails(t *testing.T) {
	_, err := LoadGuardrails(filepath.Join("testdata", "guardrails", "valid-odin"))
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a missing file: err = %v, want fs.ErrNotExist", err)
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join("testdata", "guardrails", "valid", "odin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "guardrails.yaml"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := LoadGuardrails(dir)
	if err != nil {
		t.Fatal(err)
	}
	if g.Version != 1 || len(g.Guarded) != 4 || len(g.Suite) != 1 {
		t.Fatalf("loaded %+v", g)
	}
	if g.Guarded[2].Path != "internal/{gate,ledger,lock,shrink,testguard}/**" || g.Suite[0].Tests != "^Test.*(HardStop|Policy|Secret|Guard)" {
		t.Errorf("loaded %+v", g)
	}

	for name, c := range map[string]struct{ text, want string }{
		"version 2":      {"version: 2\nguarded:\n  - path: a.go\n    why: x\n", "version"},
		"no why":         {"version: 1\nguarded:\n  - path: a.go\n    why: x\n  - path: b.go\n", "guarded/1"},
		"empty file":     {"", "guardrails.yaml"},
		"duplicate key":  {"version: 1\nversion: 1\nguarded:\n  - path: a.go\n    why: x\n", "version"},
		"unknown":        {"version: 1\nguarded:\n  - path: a.go\n    why: x\n    owner: me\n", "owner"},
		"bad glob":       {"version: 1\nguarded:\n  - path: a.go\n    why: x\n  - path: a/../b\n    why: y\n", "guarded[1]"},
		"bad regexp":     {"version: 1\nguarded:\n  - path: a.go\n    why: x\nsuite:\n  - path: a_test.go\n    tests: \"(\"\n", "suite[0]"},
		"bad suite glob": {"version: 1\nguarded:\n  - path: a.go\n    why: x\nsuite:\n  - path: /a_test.go\n    tests: ^Test\n", "suite[0]"},
	} {
		_, err := LoadGuardrails(writeGuardrails(t, c.text))
		if err == nil {
			t.Errorf("%s: loaded, want an error", name)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not name %q", name, err, c.want)
		}
	}
}

func TestLoadBaseline(t *testing.T) {
	l0, err := LoadBaseline(filepath.Join("testdata", "guardrails", "valid", "baseline-l0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(l0.Guarded) != 3 || l0.Images != nil {
		t.Errorf("l0 = %+v", l0)
	}
	ygg, err := LoadBaseline(filepath.Join("testdata", "guardrails", "valid", "baseline-yggdrasil.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ygg.Guarded) != 4 || ygg.Images == nil || ygg.Images.MinAgeDays != 14 {
		t.Errorf("yggdrasil = %+v", ygg)
	}
	for name, text := range map[string]string{"empty": "", "duplicate key": "guarded: [a]\nguarded: [b]\n"} {
		f := filepath.Join(t.TempDir(), "baseline.yaml")
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadBaseline(f); err == nil {
			t.Errorf("%s: loaded, want an error", name)
		}
	}
	for _, name := range []string{"baseline-age-0.yaml", "baseline-unknown.yaml", "baseline-empty-glob.yaml"} {
		if _, err := LoadBaseline(filepath.Join("testdata", "guardrails", "invalid", name)); err == nil {
			t.Errorf("%s loaded, want an error", name)
		}
	}
	if _, err := LoadBaseline(filepath.Join(t.TempDir(), "baseline.yaml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: err = %v", err)
	}
}

func TestGuardrailsMatch(t *testing.T) {
	g := &Guardrails{Version: 1, Guarded: []GuardedPath{
		{Path: "internal/engine/land.go", Why: "what may land"},
		{Path: "internal/{gate,ledger}/**", Why: "the gate store and the ledger"},
		{Path: "internal/**", Why: "everything else"},
	}}
	got, ok := g.Match("internal/gate/store.go")
	if !ok || got.Why != "the gate store and the ledger" {
		t.Errorf("Match = %+v, %v", got, ok)
	}
	if got, ok := g.Match("internal/other/x.go"); !ok || got.Why != "everything else" {
		t.Errorf("Match = %+v, %v", got, ok)
	}
	if _, ok := g.Match("cmd/main.go"); ok {
		t.Error("cmd/main.go matched")
	}
}

func TestSchemasValidateExamples(t *testing.T) {
	for _, kind := range []string{"valid", "invalid"} {
		files, err := filepath.Glob(filepath.Join("testdata", "guardrails", kind, "*.yaml"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: no examples (%v)", kind, err)
		}
		for _, f := range files {
			schemaName := "guardrails.schema.json"
			if strings.HasPrefix(filepath.Base(f), "baseline") {
				schemaName = "baseline.schema.json"
			}
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := decodeYAML(f, data)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			err = validate(f, schemaName, doc)
			if kind == "valid" && err != nil {
				t.Errorf("%s: %v", f, err)
			}
			if kind == "invalid" && err == nil {
				t.Errorf("%s passes %s, want a failure", f, schemaName)
			}
		}
	}
}
