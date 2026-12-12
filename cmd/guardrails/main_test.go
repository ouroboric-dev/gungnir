package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

// repo makes a git repo in a temp dir with the given tracked files (name -> content), a guardrails.yaml when
// yaml is not empty, and the given submodule-like entries (mode 160000) recorded in the index.
func repo(t *testing.T, yaml string, files map[string]string, submodules ...string) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	if yaml != "" {
		files["guardrails.yaml"] = yaml
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", name)
	}
	for _, s := range submodules {
		git("update-index", "--add", "--cacheinfo", "160000,"+sha+","+s)
	}
	return dir
}

func TestCheck(t *testing.T) {
	valid := repo(t, "version: 1\nguarded:\n  - path: \"internal/{gate,ledger}/**\"\n    why: the gate decides\n  - path: sandbox*.go\n    why: the sandbox is a boundary\n",
		map[string]string{"internal/gate/a.go": "x", "internal/gate/b.go": "x", "internal/ledger/c.go": "x", "sandbox.go": "x", "sandbox_test.go": "x", "other.go": "x"})
	unmatched := repo(t, "version: 1\nguarded:\n  - path: gate.go\n    why: the gate\n  - path: nothing/**\n    why: gone\n",
		map[string]string{"gate.go": "x"})
	sub := repo(t, "version: 1\nguarded:\n  - path: products/yggdrasil\n    why: the pointer is a decision\n",
		map[string]string{"README.md": "x"}, "products/yggdrasil")
	none := repo(t, "", map[string]string{"README.md": "x"})
	invalid := repo(t, "version: 1\nguarded:\n  - path: a/{b\n    why: bad glob\n", map[string]string{"a/b": "x"})
	suited := repo(t, "version: 1\nguarded:\n  - path: gate.go\n    why: the gate\nsuite:\n  - path: \"*_test.go\"\n    tests: ^TestGate\n",
		map[string]string{"gate.go": "x", "gate_test.go": "x", "other_test.go": "x"})
	typo := repo(t, "version: 1\nguarded:\n  - path: gate.go\n    why: the gate\nsuite:\n  - path: gaet_test.go\n    tests: ^TestGate\n",
		map[string]string{"gate.go": "x", "gate_test.go": "x"})
	// An uninitialised submodule is an empty folder inside the parent's work tree: git would answer for the parent.
	inner := filepath.Join(valid, "internal", "empty")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	notrepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(notrepo, "guardrails.yaml"), []byte("version: 1\nguarded:\n  - path: a\n    why: w\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name string
		args []string
		code int
		out  string
		err  string
	}{
		{"valid", []string{"check", valid}, 0,
			valid + "\tinternal/{gate,ledger}/**\t3 files\tthe gate decides\n" +
				valid + "\tsandbox*.go\t2 files\tthe sandbox is a boundary\n", ""},
		{"unmatched", []string{"check", unmatched}, 1,
			unmatched + "\tgate.go\t1 files\tthe gate\n" +
				unmatched + "\tnothing/**\t0 files\tgone\tUNMATCHED\n", ""},
		{"suite", []string{"check", suited}, 0,
			suited + "\tgate.go\t1 files\tthe gate\n" +
				suited + "\tsuite *_test.go\t2 files\t^TestGate\n", ""},
		{"suite unmatched", []string{"check", typo}, 1,
			typo + "\tgate.go\t1 files\tthe gate\n" +
				typo + "\tsuite gaet_test.go\t0 files\t^TestGate\tUNMATCHED\n", ""},
		{"folder inside a repo", []string{"check", inner}, 1, "", "not the top of a git work tree"},
		{"submodule", []string{"check", sub}, 0,
			sub + "\tproducts/yggdrasil\t1 files\tthe pointer is a decision\n", ""},
		{"no file", []string{"check", none}, 0, none + ": guards nothing\n", ""},
		{"invalid", []string{"check", invalid}, 1, "", invalid + ": "},
		{"not a repo", []string{"check", notrepo}, 1, "", notrepo + ": "},
		{"several, one bad", []string{"check", none, unmatched}, 1,
			none + ": guards nothing\n" + unmatched + "\tgate.go\t1 files\tthe gate\n" +
				unmatched + "\tnothing/**\t0 files\tgone\tUNMATCHED\n", ""},
		{"missing dir", []string{"check", filepath.Join(notrepo, "nonexistent")}, 1, "", "nonexistent"},
		{"dir is a file", []string{"check", filepath.Join(notrepo, "guardrails.yaml")}, 1, "", "not a directory"},
		{"no command", nil, 2, "", "usage"},
		{"no dirs", []string{"check"}, 2, "", "usage"},
		{"unknown command", []string{"map", valid}, 2, "", "usage"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			code := run(c.args, &out, &errb)
			if code != c.code {
				t.Errorf("exit %d, want %d\nstdout: %s\nstderr: %s", code, c.code, out.String(), errb.String())
			}
			if out.String() != c.out {
				t.Errorf("stdout:\n%q\nwant:\n%q", out.String(), c.out)
			}
			if c.err != "" && !strings.Contains(errb.String(), c.err) {
				t.Errorf("stderr %q does not contain %q", errb.String(), c.err)
			}
			if c.err == "" && errb.Len() != 0 {
				t.Errorf("stderr %q, want none", errb.String())
			}
		})
	}
}
