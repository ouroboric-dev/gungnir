package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/layers"
	"github.com/ouroboric-dev/gungnir/schema"
)

const (
	hub      = "https://github.com/org/"
	up       = ".ygg/guardrails/hierarchy.yaml"
	lint     = ".pre-commit-config.yaml"
	baseline = "standards/hvergelmir/baseline.yaml"
)

type texts = map[string]string

// tree is the repositories of a test, in memory: the head of each by its address, and other commits by <address>@<commit>.
type tree struct {
	repos map[string]texts
	pins  map[string]string // of the default branch of the checked repository
	own   string            // its address
}

func (s *tree) Read(_ context.Context, a schema.Address, commit string) (layers.Level, error) {
	address := strings.TrimSuffix(a.String(), ".git")
	at := address
	if commit != "" {
		at += "@" + commit
	}
	files, ok := s.repos[at]
	if !ok {
		return layers.Level{}, fmt.Errorf("%s: it is not there", a)
	}
	l := layers.Level{Files: layers.Files{}, At: strings.Repeat("1", 40)}
	if commit != "" {
		l.At = commit
	}
	if address == s.own {
		l.Pins = s.pins
	}
	for path, text := range files {
		l.Files[path] = []byte(text)
	}
	return l, nil
}

// place is a hierarchy.yaml.
func place(parent string, children ...string) string {
	text := "version: 1\n"
	if parent != "" {
		text += "parent: " + hub + parent + "\n"
	}
	if len(children) > 0 {
		text += "children:\n"
		for _, c := range children {
			text += "  - " + hub + c + "\n"
		}
	}
	return text
}

func hook(parent string) string {
	return "repos:\n  - repo: https://github.com/ouroboric-dev/gungnir\n    rev: v0.1.0\n    hooks:\n      - id: check-layers\n        args: [--parent, org/" + parent + "]\n"
}

func submodules(names ...string) string {
	text := ""
	for _, n := range names {
		text += fmt.Sprintf("[submodule %q]\n\tpath = %s\n\turl = %s%s.git\n", n, n, hub, filepath.Base(n))
	}
	return text
}

func commit(digit string) string { return strings.Repeat(digit, 40) }

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", args[0], err, out)
	}
	return strings.TrimSpace(string(out))
}

// alone keeps the operator's settings and the variables of CI out of a test.
func alone(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GITHUB_REPOSITORY", "GITHUB_SERVER_URL", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_SSH_COMMAND", "GIT_SSH"} {
		t.Setenv(name, "") // so that the test puts it back
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// checkout makes the working tree of org/<name>, or of a repository with no remote.
func checkout(t *testing.T, name string, files texts, pins map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "folder")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "--template=")
	if name != "" {
		git(t, dir, "remote", "add", "origin", hub+name+".git")
	}
	write(t, dir, texts{"CODEOWNERS": "* @org/team\n"}) // else each check of a repository with a parent warns
	write(t, dir, files)
	for path, c := range pins {
		git(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+c+","+path)
	}
	return dir
}

func write(t *testing.T, dir string, files texts) {
	t.Helper()
	for path, text := range files {
		at := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// trial runs the command and asks for its exit code and each of the texts. It returns both outputs.
func trial(t *testing.T, src layers.Source, day string, args []string, code int, want ...string) string {
	t.Helper()
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	got := run(t.Context(), args, src, func() time.Time { return at.Add(12 * time.Hour) }, &out, &errs)
	all := out.String() + errs.String()
	if got != code {
		t.Errorf("%q: exit %d, want %d\n%s", args, got, code, all)
	}
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("%q: no %q in\n%s", args, w, all)
		}
	}
	return all
}

const today = "2026-12-12"

func TestUsage(t *testing.T) {
	alone(t)
	dir := checkout(t, "top", nil, nil)
	file := filepath.Join(dir, "CODEOWNERS")
	for _, args := range [][]string{nil, {"show"}, {"check", "--today", "x"}, {"check", "-x"}, {"check", "--help"}, {"check", "--children=yes"},
		{"check", "--children", "--children", dir}, {"check", "--parent", "org/a", "--parent=org/a", dir}, {"check", "--repo", "org/a", "--repo", "org/a", dir},
		{"check", dir, dir}, {"check", ""}, {"check", dir, "--parent"}, {"check", "--parent=", dir}, {"check", "--parent", "https://github.com/a/b", dir},
		{"check", "--repo", "https://github.com/a/b", dir}, {"check", "--repo", "", dir}, {"check", filepath.Join(dir, "none")}, {"check", file}, {"check", t.TempDir()}} {
		var out, errs bytes.Buffer
		if code := run(t.Context(), args, &tree{}, time.Now, &out, &errs); code != 2 || out.Len() != 0 || !strings.HasPrefix(errs.String(), "layers: ") || !strings.HasSuffix(errs.String(), "\n"+usage) {
			t.Errorf("%q: exit %d\n%s\n%s", args, code, out.String(), errs.String())
		}
	}
	options := regexp.MustCompile(`--?[a-z]+`).FindAllString(usage, -1)
	slices.Sort(options)
	if got := slices.Compact(options); !slices.Equal(got, []string{"--children", "--parent", "--repo"}) {
		t.Errorf("the usage names %q", got)
	}
	// What cannot be checked is no bad usage.
	leaf := checkout(t, "leaf", texts{up: place("top")}, nil)
	if all := trial(t, &tree{}, today, []string{"check", leaf}, 2, hub+"top"); strings.Contains(all, "usage:") {
		t.Error(all)
	}
	t.Chdir(dir)
	trial(t, &tree{}, today, []string{"check"}, 0, "layers: ok (0 warnings); chain: top\n")
}

func TestLinesAndExitCodes(t *testing.T) {
	alone(t)
	src := &tree{repos: map[string]texts{hub + "top": {up: place("", "leaf"), "standards/a.md": "## TT-01 (MUST) x\n"}}}
	dir := checkout(t, "leaf", texts{up: place("top")}, nil)
	for _, args := range [][]string{{"check", dir}, {"check", "--parent", "org/top", dir}, {"check", dir, "--parent=org/top", "--repo=org/leaf"}} {
		if all := trial(t, src, today, args, 0); all != "layers: ok (0 warnings); chain: top > leaf\n" {
			t.Errorf("%q", all)
		}
	}
	if all := trial(t, src, today, []string{"check", "--parent", "org/other", dir}, 1); strings.Count(all, "\n") != 2 || !strings.HasPrefix(all, "layers: leaf:"+up+": ") || !strings.HasSuffix(all, "\nlayers: 1 problem; chain: top > leaf\n") {
		t.Errorf("%q", all)
	}
	write(t, dir, texts{"standards/b.md": "## TT-01 (MUST) y\n"})
	trial(t, src, today, []string{"check", dir}, 1, "layers: leaf:standards/b.md:1: ", "\nlayers: 1 problem; chain: top > leaf\n")

	// From above, with a line for each repository below.
	src.repos[hub+"mid"] = texts{up: place("top"), lint: hook("top")}
	top := checkout(t, "top", texts{up: place("", "mid")}, nil)
	if all := trial(t, src, today, []string{"check", "--children", top}, 0); all != "layers: mid: ok\nlayers: ok (0 warnings); chain: top\n" {
		t.Errorf("%q", all)
	}
	write(t, top, texts{up: place("", "mid", "gone")})
	if all := trial(t, src, today, []string{"check", top, "--children"}, 2, "layers: cannot check "+hub+"gone: ", "layers: mid: ok\n"); strings.Contains(all, "ok (") || strings.Contains(all, "usage:") {
		t.Error(all)
	}
	src.repos[hub+"mid"][lint] = "repos: []\n"
	trial(t, src, today, []string{"check", top, "--children"}, 1, "layers: cannot check "+hub+"gone: ", "layers: mid:"+lint+": no check-layers hook; add it with args: [--parent, org/top]\n", "layers: 1 problem, and not all could be checked; chain: top\n")
}

// TestTheScriptsCases holds the cases of `cli` of the company's script (check-standards.test.sh) that go on, under its names.
func TestTheScriptsCases(t *testing.T) {
	record := func(id, scope string) string {
		return "- id: " + id + "\n  rule: MD-AA-01\n  scope: [" + scope + "]\n  what: w\n  why: y\n  approved_by: founder\n  date: 2026-12-11\n  expires: 2026-12-22\n"
	}
	const exceptions = "standards/urd/exceptions.yaml"
	// root > mid > leaf and extra; mid also has a submodule of its standards.
	company := func() *tree {
		return &tree{repos: map[string]texts{
			hub + "root": {up: place(""), ".gitmodules": submodules("products/mid"), "standards/README.md": "## RT-AA-01 (MUST) x\n", "standards/x.yaml": "g: [a]\n"},
			hub + "mid": {up: place("root"), lint: hook("root"), ".gitmodules": submodules("engine/leaf", "realms/extra", "standards/mimir"),
				"standards/README.md": "## MD-AA-01 (MUST) y\nTightens: RT-AA-01\n", "standards/x.yaml": "g: [a, b]\n", exceptions: record("EX-2026-005", `"*"`) + record("EX-2026-006", "extra")},
			hub + "leaf":  {up: place("mid"), lint: hook("mid")},
			hub + "extra": {up: place("mid"), lint: hook("mid")},
		}}
	}
	pins := map[string]string{"engine/leaf": commit("1"), "realms/extra": commit("1"), "standards/mimir": commit("9")}
	// check runs the check of a repository, with changes to its working tree.
	check := func(t *testing.T, s *tree, name string, pins map[string]string, change texts) string {
		alone(t)
		dir := checkout(t, name, s.repos[hub+name], pins)
		write(t, dir, change)
		s.own, s.pins = hub+name, pins
		return dir
	}
	for name, c := range map[string]func(t *testing.T, s *tree){
		"a leaf's chain": func(t *testing.T, s *tree) {
			trial(t, s, today, []string{"check", check(t, s, "leaf", nil, nil)}, 0, "layers: ok (0 warnings); chain: root > mid > leaf\n")
		},
		"an umbrella and its children": func(t *testing.T, s *tree) {
			dir := check(t, s, "mid", pins, nil)
			trial(t, s, today, []string{"check", "--children", dir}, 0, "layers: leaf: ok\n", "layers: extra: ok\n", "layers: ok (0 warnings); chain: root > mid\n")
			// The script passed over a private child. Now one that cannot be read is named, and is no pass.
			delete(s.repos, hub+"leaf")
			trial(t, s, today, []string{"check", "--children", dir}, 2, "layers: cannot check "+hub+"leaf", "layers: extra: ok\n")
		},
		"the local level is the working tree": func(t *testing.T, s *tree) {
			dir := check(t, s, "mid", pins, texts{"standards/new.md": "## MD-AA-02 (MUST) z\n\n## MD-AA-01 (MUST) again\n"})
			trial(t, s, today, []string{"check", dir}, 1, "duplicate rule ID MD-AA-01")
		},
		"a child's pinned commit": func(t *testing.T, s *tree) {
			s.repos[hub+"leaf@"+commit("2")] = texts{up: place("root"), lint: hook("mid")}
			dir := check(t, s, "mid", map[string]string{"engine/leaf": commit("2"), "realms/extra": commit("1")}, nil)
			trial(t, s, today, []string{"check", "--children", dir}, 1, "layers: leaf:"+up+": its hierarchy.yaml names https://github.com/org/root; mid lists it (at "+commit("2"))
		},
		"a fetch fails": func(t *testing.T, s *tree) {
			dir := check(t, s, "mid", map[string]string{"engine/leaf": commit("7"), "realms/extra": commit("1")}, nil)
			if all := trial(t, s, today, []string{"check", "--children", dir}, 2, "leaf", commit("7"), "layers: extra: ok\n"); strings.Contains(all, ": ok (") || strings.Contains(all, "leaf: ok") {
				t.Error(all)
			}
			dir = check(t, s, "leaf", nil, nil)
			delete(s.repos, hub+"root")
			if all := trial(t, s, today, []string{"check", dir}, 2, "layers: "+hub+"root: it is not there\n"); strings.Contains(all, ": ok") {
				t.Error(all)
			}
		},
		"an expired * exception, the owner": func(t *testing.T, s *tree) {
			all := trial(t, s, "2027-01-01", []string{"check", check(t, s, "mid", pins, nil)}, 1, "layers: mid:"+exceptions+": EX-2026-005: expired after 2026-12-22\n")
			if strings.Contains(all, "warning: EX-2026-005") {
				t.Error(all)
			}
		},
		"an expired * exception, a repo below": func(t *testing.T, s *tree) {
			trial(t, s, "2027-01-01", []string{"check", check(t, s, "leaf", nil, nil)}, 0, "layers: mid:"+exceptions+": warning: EX-2026-005: expired after 2026-12-22\n", "layers: ok (1 warning); ")
		},
		"a file that is not UTF-8": func(t *testing.T, s *tree) {
			trial(t, s, today, []string{"check", check(t, s, "mid", pins, texts{"standards/bad.md": "# Bad \xff\n"})}, 1, "layers: mid:standards/bad.md")
		},
		"the repo's identity": func(t *testing.T, s *tree) {
			dir := check(t, s, "leaf", nil, nil)
			git(t, dir, "remote", "remove", "origin")
			trial(t, s, today, []string{"check", dir}, 2, "--repo")
			trial(t, s, today, []string{"check", "--repo", "org/leaf", dir}, 0)
			trial(t, s, today, []string{"check", "--repo", "not-a-repo", dir}, 2, "layers: --repo: not of the form <owner>/<repository>\n")
			t.Setenv("GITHUB_REPOSITORY", "org/leaf")
			trial(t, s, today, []string{"check", dir}, 0)
		},
		"a submodule umbrella.yaml does not list": func(t *testing.T, s *tree) {
			trial(t, s, today, []string{"check", check(t, s, "extra", nil, nil)}, 0, "chain: root > mid > extra\n")
			// It is checked from above now.
			s.repos[hub+"extra"][up] = place("root")
			trial(t, s, today, []string{"check", "--children", check(t, s, "mid", pins, nil)}, 1, "layers: extra:"+up+": its hierarchy.yaml names https://github.com/org/root; mid lists it\n")
		},
		"a submodule of standards/ is not in the tree": func(t *testing.T, s *tree) {
			if all := trial(t, s, today, []string{"check", "--children", check(t, s, "mid", pins, nil)}, 0); strings.Contains(all, "mimir") {
				t.Error(all)
			}
		},
		"an exception's scope names an unlisted submodule": func(t *testing.T, s *tree) {
			if all := trial(t, s, today, []string{"check", check(t, s, "mid", pins, nil)}, 0); strings.Contains(all, "scope") {
				t.Error(all)
			}
		},
		"a child with no pin in the index": func(t *testing.T, s *tree) {
			trial(t, s, today, []string{"check", "--children", check(t, s, "mid", map[string]string{"realms/extra": commit("1")}, nil)}, 1, "layers: mid:.gitmodules: ", "engine/leaf")
		},
		"git's hook variables": func(t *testing.T, s *tree) {
			other := check(t, s, "leaf", nil, nil)
			git(t, other, "add", "CODEOWNERS")
			index := filepath.Join(other, ".git", "index")
			before, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			dir := check(t, s, "leaf", nil, nil)
			t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
			trial(t, s, today, []string{"check", "--repo", "org/leaf", dir}, 0)
			if after, err := os.ReadFile(index); err != nil || !bytes.Equal(before, after) {
				t.Errorf("the index of the other repository changed, error %v", err)
			}
		},
		"the root and its child umbrella": func(t *testing.T, s *tree) {
			trial(t, s, today, []string{"check", "--children", check(t, s, "root", map[string]string{"products/mid": commit("1")}, nil)}, 0, "layers: mid: ok\n", "chain: root\n")
		},
		"a child umbrella's data": func(t *testing.T, s *tree) {
			dir := check(t, s, "root", map[string]string{"products/mid": commit("1")}, texts{"standards/x.yaml": "g: [a, c]\n"})
			trial(t, s, today, []string{"check", "--children", dir}, 1, "layers: mid:standards/x.yaml: g: drops c")
		},
		"a child umbrella's rules": func(t *testing.T, s *tree) {
			dir := check(t, s, "root", map[string]string{"products/mid": commit("1")}, texts{"standards/more.md": "## MD-AA-01 (MUST) z\n"})
			trial(t, s, today, []string{"check", "--children", dir}, 1, "layers: mid:standards/README.md:1: ", "duplicate rule ID MD-AA-01")
		},
	} {
		t.Run(name, func(t *testing.T) { c(t, company()) })
	}
}

func TestAnotherCompany(t *testing.T) {
	alone(t)
	limit := func(days string) texts {
		return texts{up: place("house-rules"), baseline: "images: {min_age_days: " + days + "}\n"}
	}
	src := &tree{repos: map[string]texts{hub + "house-rules": {up: place("", "shop"), baseline: "images: {min_age_days: 14}\n"}}}
	dir := checkout(t, "shop", limit("21"), nil)
	trial(t, src, today, []string{"check", "--parent", "org/house-rules", dir}, 0, "layers: ok (0 warnings); chain: house-rules > shop\n")
	write(t, dir, limit("7"))
	trial(t, src, today, []string{"check", "--parent", "org/house-rules", dir}, 1, "layers: shop:"+baseline+": images.min_age_days: 7 loosens 14 (house-rules)\n")
}

// built is the command. It is built before alone(t), whose empty HOME has no modules, and never fetches one.
func built(t *testing.T) string {
	t.Helper()
	t.Setenv("GOPROXY", "off")
	at := filepath.Join(t.TempDir(), "layers")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", at, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return at
}

// host serves repositories on 127.0.0.1, and git's settings turn https://github.com/ into its address.
type host struct {
	root       string
	hung, left chan struct{} // with hangs, a request for a pack has no answer: it came, and its connection ended
	hangs      bool
}

func serve(t *testing.T, hangs bool) *host {
	t.Helper()
	program, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	h := &host{root: t.TempDir(), hung: make(chan struct{}, 9), left: make(chan struct{}, 9), hangs: hangs}
	backend := &cgi.Handler{Path: filepath.Join(strings.TrimSpace(string(program)), "git-http-backend"),
		Env: []string{"GIT_PROJECT_ROOT=" + h.root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}, Stderr: io.Discard}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		if h.hangs && bytes.Contains(body, []byte("command=fetch")) {
			h.hung <- struct{}{}
			<-r.Context().Done()
			h.left <- struct{}{}
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	home := t.TempDir()
	write(t, home, texts{"ca.pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})),
		"config": "[http]\n\tsslCAInfo = " + filepath.Join(home, "ca.pem") + "\n[url \"" + server.URL + "/\"]\n\tinsteadOf = https://github.com/\n"})
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "config"))
	return h
}

// commit makes the bare repository org/<name>.
func (h *host) commit(t *testing.T, name string, files texts) {
	t.Helper()
	dir := filepath.Join(h.root, "org", name+".git")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "--bare", "--template=", "-b", "trunk")
	git(t, dir, "config", "uploadpack.allowFilter", "true")
	var in bytes.Buffer
	in.WriteString("commit refs/heads/trunk\ncommitter t <t@example.com> 1 +0000\ndata 0\n")
	for path, text := range files {
		fmt.Fprintf(&in, "M 100644 inline %s\ndata %d\n%s\n", path, len(text), text)
	}
	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	cmd.Stdin = &in
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func ran(t *testing.T, program string, args ...string) (string, int) {
	t.Helper()
	out, err := exec.Command(program, args...).CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	code := 0
	if exit != nil {
		code = exit.ExitCode()
	}
	return string(out), code
}

func TestTheBuiltCommand(t *testing.T) {
	program := built(t)
	alone(t)
	h := serve(t, false)
	h.commit(t, "top", texts{up: place("", "leaf"), "standards/x.yaml": "g: [a, b]\n"})
	dir := checkout(t, "leaf", texts{up: place("top"), "standards/x.yaml": "g: [a, b, c]\n"}, nil)
	if out, code := ran(t, program, "check", "--parent", "org/top", dir); code != 0 || out != "layers: ok (0 warnings); chain: top > leaf\n" {
		t.Errorf("exit %d: %s", code, out)
	}
	write(t, dir, texts{"standards/x.yaml": "g: [a, c]\n"})
	if out, code := ran(t, program, "check", "--parent", "org/top", dir); code != 1 || out != "layers: leaf:standards/x.yaml: g: drops b from top\nlayers: 1 problem; chain: top > leaf\n" {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestTheBuiltCommandHasNoOtherWayIn(t *testing.T) {
	program := built(t)
	alone(t)
	h := serve(t, false)
	h.commit(t, "top", texts{up: place("", "leaf")})
	leaf := texts{up: place("top")}
	dir := checkout(t, "leaf", leaf, nil)
	files := "file://" + h.root + "/"
	write(t, dir, texts{up: "version: 1\nparent: " + files + "org/top.git\n"})
	if out, code := ran(t, program, "check", dir); code != 2 || strings.Contains(out, "ok") {
		t.Errorf("exit %d: %s", code, out)
	}
	write(t, dir, leaf)
	if out, code := ran(t, program, "check", dir); code != 0 {
		t.Errorf("exit %d: %s", code, out)
	}
	config := filepath.Join(t.TempDir(), "config")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	write(t, filepath.Dir(config), texts{"config": "[url \"" + files + "\"]\n\tinsteadOf = https://github.com/\n[protocol]\n\tallow = always\n"})
	if out, code := ran(t, program, "check", dir); code != 2 || !strings.Contains(out, "a transport that is not https or ssh") {
		t.Errorf("exit %d: %s", code, out)
	}
	for _, option := range []string{"--today=2020-01-01", "--now=2020-01-01", "--source=x", "--github=" + files, "--root=org/top", "--allow=file"} {
		if out, code := ran(t, program, "check", option, dir); code != 2 || !strings.HasSuffix(out, usage) {
			t.Errorf("%s: exit %d: %s", option, code, out)
		}
	}
	if out, code := ran(t, program); code != 2 || !strings.HasSuffix(out, usage) {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestAnInterrupt(t *testing.T) {
	program := built(t)
	alone(t)
	h := serve(t, true)
	h.commit(t, "top", texts{up: place("", "leaf")})
	dir := checkout(t, "leaf", texts{up: place("top")}, nil)
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		temporary := t.TempDir()
		cmd := exec.Command(program, "check", dir)
		cmd.Env = append(os.Environ(), "TMPDIR="+temporary)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan error, 1)
		go func() { ended <- cmd.Wait() }()
		wait := func(what string, c <-chan struct{}) {
			t.Helper()
			select {
			case <-c:
			case <-time.After(20 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatalf("%v: %s\n%s", s, what, out.String())
			}
		}
		wait("no fetch came", h.hung)
		if folders, err := os.ReadDir(temporary); err != nil || len(folders) == 0 {
			t.Fatalf("no temporary folder, error %v", err)
		}
		if err := cmd.Process.Signal(s); err != nil {
			t.Fatal(err)
		}
		wait("git still runs", h.left)
		select {
		case <-ended:
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("%v: it did not end", s)
		}
		if code := cmd.ProcessState.ExitCode(); code != 2 || out.String() != "layers: it was stopped before the check ended\n" {
			t.Errorf("%v: exit %d: %s", s, code, out.String())
		}
		if folders, err := os.ReadDir(temporary); err != nil || len(folders) != 0 {
			t.Errorf("%v: %d folders are left, error %v", s, len(folders), err)
		}
	}
}
