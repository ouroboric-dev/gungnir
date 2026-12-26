package layers

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// host serves the bare repositories that a test makes, over https on 127.0.0.1, with git's own server program.
type host struct {
	*httptest.Server
	root    string
	fetches atomic.Int32  // the requests for a pack
	hangs   atomic.Bool   // a request for a pack then has no answer
	hung    chan struct{} // gets a value when such a request begins
	left    chan struct{} // and when its client is gone
	front   atomic.Value  // a front
}

// front answers a request itself, and returns true, or leaves it to git.
type front func(w http.ResponseWriter, r *http.Request) bool

func serve(t *testing.T) *host {
	t.Helper()
	program, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	h := &host{root: t.TempDir(), hung: make(chan struct{}, 9), left: make(chan struct{}, 9)}
	if err := os.Mkdir(filepath.Join(h.root, "org"), 0o755); err != nil {
		t.Fatal(err)
	}
	backend := &cgi.Handler{Path: filepath.Join(strings.TrimSpace(string(program)), "git-http-backend"),
		Env: []string{"GIT_PROJECT_ROOT=" + h.root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}, Stderr: io.Discard}
	h.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f, ok := h.front.Load().(front); ok && f(w, r) {
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		text := body
		if r.Header.Get("Content-Encoding") == "gzip" {
			z, err := gzip.NewReader(bytes.NewReader(body))
			if err != nil {
				t.Error(err)
				return
			}
			text, _ = io.ReadAll(z)
		}
		if bytes.Contains(text, []byte("command=fetch")) {
			h.fetches.Add(1)
			if h.hangs.Load() {
				h.hung <- struct{}{}
				<-r.Context().Done()
				h.left <- struct{}{}
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { h.CloseClientConnections(); h.Close() }) // a child of git that still runs would hold up Close
	home := t.TempDir()
	write(t, home, "ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: h.Certificate().Raw})))
	write(t, home, "config", "[http]\n\tsslCAInfo = "+filepath.Join(home, "ca.pem")+"\n")
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return h
}

func (h *host) dir(name string) string { return filepath.Join(h.root, "org", name+".git") }

func (h *host) address(t *testing.T, name string) schema.Address {
	t.Helper()
	a, err := schema.ParseAddress(h.URL + "/org/" + name + ".git")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func gitIn(t *testing.T, dir string, in io.Reader, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"--git-dir=" + dir}, args...)...)
	var out, errs bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, &out, &errs
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v: %s", args[0], err, errs.String())
	}
	return strings.TrimSpace(out.String())
}

// entry is one path of a commit. A mode of "" is a plain file.
type entry struct{ mode, text string }

const (
	linkMode      = "120000"
	submoduleMode = "160000"
)

func files(m map[string]string) map[string]entry {
	entries := map[string]entry{}
	for path, text := range m {
		entries[path] = entry{"", text}
	}
	return entries
}

// commit makes a commit with these paths alone on the default branch, trunk, and returns its ID.
func (h *host) commit(t *testing.T, name string, entries map[string]entry) string {
	t.Helper()
	dir := h.dir(name)
	var in bytes.Buffer
	in.WriteString("commit refs/heads/trunk\ncommitter t <t@example.com> 1 +0000\ndata 0\n")
	if _, err := os.Stat(dir); err != nil {
		gitIn(t, dir, nil, "init", "-q", "--bare", "--template=", "-b", "trunk")
		gitIn(t, dir, nil, "config", "uploadpack.allowFilter", "true")
	} else {
		fmt.Fprintf(&in, "from %s\ndeleteall\n", gitIn(t, dir, nil, "rev-parse", "refs/heads/trunk"))
	}
	forbidden := "" // git itself writes no .gitmodules that is a link, so that one goes into the tree as it is
	for _, path := range sortedKeys(entries) {
		switch e := entries[path]; e.mode {
		case submoduleMode:
			commit := strings.Repeat("0", 39) + "1"
			if commitID.MatchString(e.text) {
				commit = e.text
			}
			fmt.Fprintf(&in, "M 160000 %s %s\n", commit, path)
		case linkMode:
			if path == gitmodules {
				forbidden = e.text
				continue
			}
			fmt.Fprintf(&in, "M 120000 inline %s\ndata %d\n%s\n", path, len(e.text), e.text)
		default:
			fmt.Fprintf(&in, "M 100644 inline %s\ndata %d\n%s\n", path, len(e.text), e.text)
		}
	}
	gitIn(t, dir, &in, "fast-import", "--quiet", "--force")
	if forbidden != "" {
		blob := gitIn(t, dir, strings.NewReader(forbidden), "hash-object", "-w", "--stdin")
		top := gitIn(t, dir, nil, "ls-tree", "trunk") + "\n120000 blob " + blob + "\t" + gitmodules + "\n"
		h.setTree(t, name, gitIn(t, dir, strings.NewReader(strings.TrimLeft(top, "\n")), "mktree"))
	}
	return gitIn(t, dir, nil, "rev-parse", "refs/heads/trunk")
}

// setTree makes a commit with this tree on the default branch.
func (h *host) setTree(t *testing.T, name, tree string) {
	t.Helper()
	in := "commit refs/heads/trunk\ncommitter t <t@example.com> 1 +0000\ndata 0\nM 040000 " + tree + " \n"
	gitIn(t, h.dir(name), strings.NewReader(in), "fast-import", "--quiet", "--force")
}

// noise is text that does not compress.
func noise(size int) string {
	b := make([]byte, size)
	rand.NewChaCha8([32]byte{1}).Read(b)
	return string(b)
}

func readAt(t *testing.T, a schema.Address, commit string) Level {
	t.Helper()
	l, err := newGitSource().Read(t.Context(), a, commit)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func layer(baselineText string) map[string]entry {
	return files(map[string]string{
		"standards/" + baseline: baselineText, "standards/a.md": "## OU-AA-01 (MUST) x\n", ".ygg/guardrails/hierarchy.yaml": "version: 1\n",
		".gitmodules": "", ".pre-commit-config.yaml": "repos: []\n", "README.md": "read by nobody", "standards/logo.png": "nor this", ".ygg/factory.yaml": "nor that"})
}

func TestReadAtHeadAndAtACommit(t *testing.T) {
	h := serve(t)
	first := h.commit(t, "top", layer("a: 1\n"))
	second := h.commit(t, "top", layer("a: 2\n"))
	a := h.address(t, "top")
	for commit, c := range map[string]struct{ at, text string }{"": {second, "a: 2\n"}, first: {first, "a: 1\n"}, second: {second, "a: 2\n"}} {
		l := readAt(t, a, commit)
		if l.Name != "top" || !l.Addr.Same(a) || l.At != c.at || string(l.Files["standards/"+baseline]) != c.text {
			t.Errorf("%q: %s %s at %s: %q", commit, l.Name, l.Addr, l.At, l.Files["standards/"+baseline])
		}
		want := []string{".gitmodules", ".pre-commit-config.yaml", ".ygg/guardrails/hierarchy.yaml", "standards/a.md", "standards/" + baseline}
		if got := sortedKeys(l.Files); !slices.Equal(got, want) {
			t.Errorf("files %q", got)
		}
		expect(t, problemsOf(l))
	}
	// A repository with none of the files is a level with no rules.
	h.commit(t, "none", files(map[string]string{"README.md": "x"}))
	if l := readAt(t, h.address(t, "none"), ""); len(l.Files)+len(l.Odd) != 0 {
		t.Errorf("%+v", l)
	}
	// Bytes and names come through as they are.
	odd := map[string]string{"standards/a b\u202e\\é.md": "\x00\xff\n\n", "standards/empty.md": "", "standards/same.md": "\x00\xff\n\n"}
	h.commit(t, "odd", files(odd))
	l := readAt(t, h.address(t, "odd"), "")
	for path, text := range odd {
		if got, ok := l.Files[path]; !ok || string(got) != text {
			t.Errorf("%q: %q", path, got)
		}
	}
}

func TestThePinsOfACommit(t *testing.T) {
	h := serve(t)
	id := func(c string) string { return strings.Repeat(c, 40) }
	all := files(texts{"x.txt": "x", "folder/y.txt": "y",
		gitmodules: submodule("a", "a", "../a") + submodule("b", "deep/er/b/", "../b") + submodule("c", ":(top)c*", "../c") + submodule("d", "deep/none", "../d") +
			submodule("e", "x.txt", "../e") + submodule("f", "folder", "../f") + submodule("g", "../up", "../g") + submodule("h", "/abs", "../h") + submodule("i", "-i", "../i") +
			"[submodule \"j\"]\n\tpath = j\n\tpath = a\n\turl = ../j\n[submodule \"k\"]\n\turl = ../k\n"})
	for path, commit := range map[string]string{"a": id("a"), "deep/er/b": id("b"), ":(top)c*": id("c"), "cc": id("d"), "j": id("e"), "other": id("f"), "-i": id("9")} {
		all[path] = entry{submoduleMode, commit}
	}
	first := h.commit(t, "top", all)
	a := h.address(t, "top")
	want := map[string]string{"a": id("a"), "deep/er/b": id("b"), ":(top)c*": id("c")}
	if l := readAt(t, a, ""); !maps.Equal(l.Pins, want) {
		t.Errorf("pins %q", l.Pins)
	}
	all["a"] = entry{submoduleMode, id("2")}
	h.commit(t, "top", all)
	if l := readAt(t, a, first); !maps.Equal(l.Pins, want) {
		t.Errorf("at the first commit: %q", l.Pins)
	}
	if l := readAt(t, a, ""); l.Pins["a"] != id("2") {
		t.Errorf("at the head: %q", l.Pins)
	}
	// With no path that git takes there is nothing to ask for, and not everything. So it is with too many.
	h.commit(t, "none", map[string]entry{gitmodules: {"", submodule("i", "-i", "../i")}, up: {"", parent("")}, "a": {submoduleMode, id("a")}})
	if l := readAt(t, h.address(t, "none"), ""); len(l.Pins) != 0 {
		t.Errorf("pins %q", l.Pins)
	}
	var many strings.Builder
	for n := range mostChildren + 1 {
		many.WriteString(submodule(fmt.Sprint(n), fmt.Sprint(n), "../a"))
	}
	h.commit(t, "many", map[string]entry{gitmodules: {"", many.String()}, up: {"", parent("")}, "7": {submoduleMode, id("a")}})
	if l := readAt(t, h.address(t, "many"), ""); len(l.Pins) != 0 {
		t.Errorf("pins %q", l.Pins)
	}
	// A list that git cannot read is a problem of the check, and does not stop the read.
	h.commit(t, "bad", files(texts{gitmodules: "[submodule\n"}))
	if l := readAt(t, h.address(t, "bad"), ""); l.Pins != nil {
		t.Errorf("pins %q", l.Pins)
	}
}

func TestOnlyWhatIsRead(t *testing.T) {
	h := serve(t)
	entries := layer("a: 1\n")
	id := h.commit(t, "top", entries)
	dir := t.TempDir()
	if _, err := newGitSource().read(t.Context(), dir, h.address(t, "top"), ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_NO_LAZY_FETCH", "1")
	there := gitIn(t, filepath.Join(dir, "git"), nil, "cat-file", "--batch-all-objects", "--batch-check")
	for path := range entries {
		blob := gitIn(t, h.dir("top"), nil, "rev-parse", id+":"+path)
		if strings.Contains(there, blob+" blob") != isRead(path) {
			t.Errorf("%s is %s; the folder holds\n%s", path, blob, there)
		}
	}
}

// TestALinkInACommit asks that a commit and a working tree with the same paths have the same problems.
func TestALinkInACommit(t *testing.T) {
	h := serve(t)
	type change struct{ path, mode, text string }
	var changes []change
	for _, path := range []string{"standards", "standards/hvergelmir", "standards/" + baseline, "standards/urd", ".ygg", ".ygg/guardrails", ".ygg/guardrails/hierarchy.yaml", ".ygg/guardrails/x",
		".gitmodules", ".pre-commit-config.yaml", "standards/deep/x.png", ".ygg/other", ".ygg/hierarchy.yaml", ".ygg/Guardrails", "Standards", "README.md"} {
		changes = append(changes, change{path, linkMode, "nothing"}, change{path, submoduleMode, ""}, change{path, "", "x"}, change{path + "/x", "", "x"})
	}
	for _, path := range []string{"standards/new.yml", "standards/a.MD", "standards/hvergelmir/Baseline.yaml", ".ygg/guardrails/hierarchy.yml", ".ygg/Guardrails/hierarchy.yaml",
		"Standards/a.md", ".YGG/guardrails/hierarchy.yaml", ".GitModules", ".pre-commit-config.yml", "standards/a.txt", "standards/a.md/b.md"} {
		changes = append(changes, change{path, "", "a: 1\n"})
	}
	// These say the words; the rest only has to agree with the working tree.
	words := map[change]string{
		{"standards", linkMode, "nothing"}:                      "standards: is a symbolic link",
		{"standards/hvergelmir", linkMode, "nothing"}:           "standards/hvergelmir: is a symbolic link",
		{"standards/" + baseline, linkMode, "nothing"}:          "standards/" + baseline + ": is a symbolic link",
		{".ygg", linkMode, "nothing"}:                           ".ygg: is a symbolic link",
		{".ygg/guardrails", linkMode, "nothing"}:                ".ygg/guardrails: is a symbolic link",
		{".ygg/guardrails/hierarchy.yaml", linkMode, "nothing"}: ".ygg/guardrails/hierarchy.yaml: is a symbolic link",
		{".gitmodules", linkMode, "nothing"}:                    ".gitmodules: is a symbolic link",
		{".pre-commit-config.yaml", linkMode, "nothing"}:        ".pre-commit-config.yaml: is a symbolic link",
		{"standards", submoduleMode, ""}:                        "standards: is a submodule",
		{"standards/hvergelmir", submoduleMode, ""}:             "standards/hvergelmir: is a submodule",
		{".ygg", submoduleMode, ""}:                             ".ygg: is a submodule",
		{".ygg/guardrails", submoduleMode, ""}:                  ".ygg/guardrails: is a submodule",
		{"standards", "", "x"}:                                  "standards: is a file, where the check expects a folder",
		{".gitmodules/x", "", "x"}:                              ".gitmodules: is a folder, where the check expects a file",
		{"standards/" + baseline + "/x", "", "x"}:               "standards/" + baseline + ": is a folder",
		{"standards/new.yml", "", "a: 1\n"}:                     "standards/new.yml: the check does not read this name: write standards/new.yaml",
		{"Standards/a.md", "", "a: 1\n"}:                        "Standards: the check does not read this name: write standards",
		{".pre-commit-config.yml", "", "a: 1\n"}:                ".pre-commit-config.yml: the check does not read this name: write .pre-commit-config.yaml",
		{".ygg/hierarchy.yaml", "", "x"}:                        ".ygg/hierarchy.yaml: the check does not read this name: write .ygg/guardrails/hierarchy.yaml",
	}
	base := map[string]string{"standards/" + baseline: "images: {min_age_days: 7}\n", ".ygg/guardrails/hierarchy.yaml": "version: 1\n", ".gitmodules": "", ".pre-commit-config.yaml": "repos: []\n"}
	for i, c := range changes {
		entries := files(base)
		for path := range entries { // what stands in the way of the new path
			if path == c.path || isBelow(path, c.path) || isBelow(c.path, path) {
				delete(entries, path)
			}
		}
		entries[c.path] = entry{c.mode, c.text}
		name := fmt.Sprintf("low%d", i)
		h.commit(t, name, entries)
		dir := t.TempDir()
		for path, e := range entries {
			switch e.mode {
			case linkMode:
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(e.text, filepath.Join(dir, path)); err != nil {
					t.Fatal(err)
				}
			case submoduleMode:
				write(t, dir, path+"/.git", "gitdir: x\n")
			default:
				write(t, dir, path, e.text)
			}
		}
		of := func(l Level) []string {
			var lines []string
			for _, p := range problemsOf(above(), l) {
				lines = append(lines, p.String())
			}
			slices.Sort(lines)
			return lines
		}
		tree, commit := of(readLevel(t, dir, name)), of(readAt(t, h.address(t, name), ""))
		if !slices.Equal(tree, commit) {
			t.Errorf("%+v:\nworking tree %q\ncommit       %q", c, tree, commit)
		}
		if want, ok := words[c]; ok && !slices.ContainsFunc(commit, func(p string) bool { return strings.HasPrefix(p, name+":"+want) }) {
			t.Errorf("%+v: %q, want %s", c, commit, want)
		}
	}
}

// refused asks that the reading fails with one line that starts with the address.
func refused(t *testing.T, s *gitSource, a schema.Address, commit, want string) {
	t.Helper()
	l, err := s.Read(t.Context(), a, commit)
	if err == nil {
		t.Errorf("read %d files, want %s", len(l.Files), want)
		return
	}
	if text := err.Error(); !strings.HasPrefix(text, a.String()+": ") || !strings.Contains(text, want) || strings.Contains(text, "\n") {
		t.Errorf("error %q\nwant %s", text, want)
	}
}

func TestTooManyFiles(t *testing.T) {
	h := serve(t)
	entries := map[string]entry{"standards/logo.png": {"", "x"}}
	for i := range 1000 {
		entries[fmt.Sprintf("standards/%d.md", i)] = entry{"", fmt.Sprint(i)}
	}
	h.commit(t, "enough", entries)
	if l := readAt(t, h.address(t, "enough"), ""); len(l.Files) != 1000 {
		t.Errorf("%d files", len(l.Files))
	}
	entries[".gitmodules"] = entry{"", ""}
	h.commit(t, "many", entries)
	h.fetches.Store(0)
	refused(t, newGitSource(), h.address(t, "many"), "", "holds more than 1,000 files that the check reads")
	if n := h.fetches.Load(); n != 1 {
		t.Errorf("%d fetches", n)
	}
}

// A few small trees, each of which holds the next one many times, make a list of names with no end in sight.
func TestAListOfFilesTooLarge(t *testing.T) {
	h := serve(t)
	h.commit(t, "deep", files(map[string]string{"standards/x.png": ""}))
	dir := h.dir("deep")
	tree := gitIn(t, dir, nil, "rev-parse", "trunk:standards")
	for range 8 {
		var in strings.Builder
		for i := range 100 {
			fmt.Fprintf(&in, "040000 tree %s\t%02d\n", tree, i)
		}
		tree = gitIn(t, dir, strings.NewReader(in.String()), "mktree")
	}
	tree = gitIn(t, dir, strings.NewReader("040000 tree "+tree+"\tstandards\n"), "mktree")
	h.setTree(t, "deep", tree)
	refused(t, newGitSource(), h.address(t, "deep"), "", "the list of its files is larger than 10 MiB")

	h.commit(t, "long", files(map[string]string{"standards/" + strings.Repeat(strings.Repeat("a", 250)+"/", 20) + "x": ""}))
	refused(t, newGitSource(), h.address(t, "long"), "", "a path of more than 4,096 bytes")
}

func TestAFetchTooLarge(t *testing.T) {
	h := serve(t)
	h.commit(t, "large", files(map[string]string{"standards/a.md": noise(12 << 20)}))
	const want = "a fetch of more than 10 MiB"
	a := h.address(t, "large")
	dir := t.TempDir()
	if _, err := newGitSource().read(t.Context(), dir, a, ""); err == nil || err.Error() != want {
		t.Errorf("error %v", err)
	}
	largest := int64(0)
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err == nil {
			largest = max(largest, info.Size())
		}
		return err
	})
	if err != nil || largest > 10<<20 || largest < 1<<20 {
		t.Errorf("a file of %d bytes, error %v", largest, err)
	}
	t.Logf("sh stopped the fetch at %d bytes", largest)

	refused(t, newGitSource(), a, "", want)
	// A shell that counts in larger units lets the pack through, and its size is asked.
	s := newGitSource()
	s.blocks *= 4
	refused(t, s, a, "", want)

	// Many files, each of them small, are one fetch too.
	many := map[string]string{}
	for i, text := 0, noise(12<<20); i < 60; i++ {
		many[fmt.Sprintf("standards/%d.md", i)] = text[i*200<<10:][:200<<10]
	}
	h.commit(t, "many", files(many))
	refused(t, newGitSource(), h.address(t, "many"), "", want)
}

// zeros gives zero bytes without end.
type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestAFileThatUnpacksTooLarge(t *testing.T) {
	h := serve(t)
	mib := strings.Repeat("x", 1<<20)
	h.commit(t, "fits", files(map[string]string{"standards/a.md": mib}))
	if l := readAt(t, h.address(t, "fits"), ""); len(l.Files["standards/a.md"]) != 1<<20 {
		t.Error("a file of 1 MiB is not read")
	}
	h.commit(t, "over", files(map[string]string{"standards/a.md": mib + "x"}))
	refused(t, newGitSource(), h.address(t, "over"), "", "standards/a.md is larger than 1 MiB")
	many := map[string]string{}
	for i := range 10 {
		many[fmt.Sprintf("standards/%d.md", i)] = mib
	}
	h.commit(t, "ten", files(many))
	if l := readAt(t, h.address(t, "ten"), ""); len(l.Files) != 10 {
		t.Errorf("%d files", len(l.Files))
	}
	many["standards/10.md"] = mib
	h.commit(t, "eleven", files(many))
	refused(t, newGitSource(), h.address(t, "eleven"), "", "its files are larger than 10 MiB together")

	h.commit(t, "zeros", files(map[string]string{"README.md": ""}))
	dir := h.dir("zeros")
	blob := gitIn(t, dir, io.LimitReader(zeros{}, 300<<20), "hash-object", "-w", "--stdin")
	gitIn(t, dir, strings.NewReader("commit refs/heads/trunk\ncommitter t <t@example.com> 1 +0000\ndata 0\nM 100644 "+blob+" standards/a.md\n"), "fast-import", "--quiet", "--force")
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	refused(t, newGitSource(), h.address(t, "zeros"), "", "standards/a.md is larger than 1 MiB")
	calls, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(calls, []byte("cat-file --batch-check")) || bytes.Contains(calls, []byte("cat-file --batch\n")) {
		t.Errorf("the sizes were not asked, or the contents were:\n%s", calls)
	}
}

func TestTheTimeLimit(t *testing.T) {
	h := serve(t)
	h.commit(t, "slow", layer("a: 1\n"))
	h.hangs.Store(true)
	f := &layerFetch{gitSource: newGitSource(), dir: t.TempDir(), address: h.address(t, "slow")}
	if _, err := f.local(t.Context(), "", "init", "-q", "--bare", "--template="); err != nil {
		t.Fatal(err)
	}
	f.timeout = 3 * time.Second // of the fetch alone
	if err := f.fetch(t.Context(), "HEAD"); err == nil || err.Error() != "git did not end within 3s" {
		t.Errorf("error %v", err)
	}
	select {
	case <-h.left: // the connection was that of git's child
	case <-time.After(20 * time.Second):
		t.Error("the child of git still runs")
	}
}

func TestAFailureNamesTheRepository(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	refused(t, newGitSource(), h.address(t, "gone"), "", "the host has no such repository, or does not show it")
	refused(t, newGitSource(), h.address(t, "top"), strings.Repeat("1", 40), "the fetch failed")
	h.fetches.Store(0)
	for _, commit := range []string{"trunk", "--upload-pack=x", strings.Repeat("1", 39), strings.Repeat("A", 40), strings.Repeat("1", 40) + "\n"} {
		refused(t, newGitSource(), h.address(t, "top"), commit, "is not the ID of a commit")
	}
	if h.fetches.Load() != 0 {
		t.Error("git was asked for a commit that is none")
	}
	refused(t, newGitSource(), h.address(t, "top"), gitIn(t, h.dir("top"), nil, "rev-parse", "trunk^{tree}"), "")
	tag := gitIn(t, h.dir("top"), strings.NewReader("object "+gitIn(t, h.dir("top"), nil, "rev-parse", "trunk")+"\ntype commit\ntag x\ntagger t <t@example.com> 1 +0000\n\n"), "mktag")
	refused(t, newGitSource(), h.address(t, "top"), tag, tag+" is not the ID of a commit")
	gitIn(t, h.dir("empty"), nil, "init", "-q", "--bare", "--template=")
	refused(t, newGitSource(), h.address(t, "empty"), "", "the repository has no commit at its HEAD")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	refused(t, newGitSource(), h.address(t, "top"), "", `"sh": executable file not found`)
	if err := os.Symlink("/bin/sh", filepath.Join(bin, "sh")); err != nil {
		t.Fatal(err)
	}
	refused(t, newGitSource(), h.address(t, "top"), "", "git: not found")
}

func TestTheFolderGoes(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	h.commit(t, "large", files(map[string]string{"standards/a.md": noise(12 << 20)}))
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	empty := func(after string) {
		t.Helper()
		if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
			t.Errorf("after %s: %v, %v", after, left, err)
		}
	}
	readAt(t, h.address(t, "top"), "")
	empty("a success")
	refused(t, newGitSource(), h.address(t, "gone"), "", "")
	empty("a failure")
	refused(t, newGitSource(), h.address(t, "large"), "", "")
	empty("a fetch that was stopped")
	h.hangs.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { <-h.hung; cancel() }()
	if _, err := newGitSource().Read(ctx, h.address(t, "top"), ""); err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
		t.Errorf("error %v", err)
	}
	empty("a cancelled context")
}

// tree writes a tree with its entries as they come, in an order or with a name that git itself would not write.
func (h *host) tree(t *testing.T, name string, entries ...[3]string) string {
	t.Helper()
	var in strings.Builder
	for _, e := range entries { // mode, name and ID
		id, err := hex.DecodeString(e[2])
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&in, "%s %s\x00%s", e[0], e[1], id)
	}
	return gitIn(t, h.dir(name), strings.NewReader(in.String()), "hash-object", "-t", "tree", "-w", "--stdin", "--literally")
}

// git trusts that a tree is in order, and stops to look for standards/ where it should have come.
func TestATreeOutOfOrder(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	id := func(path string) string { return gitIn(t, h.dir("top"), nil, "rev-parse", "trunk:"+path) }
	const file, folder = "100644", "40000"
	text, other, all, guardrails := id("standards/"+baseline), id(".gitmodules"), id("standards"), id(".ygg/guardrails")
	for name, c := range map[string]struct {
		entries [][3]string
		bad     string
	}{
		"standards after zz":     {[][3]string{{file, "zz", text}, {folder, "standards", all}}, "standards"},
		"a path as a name":       {[][3]string{{file, "standards/" + baseline, text}}, "standards/" + baseline},
		"a folder twice":         {[][3]string{{folder, "standards", all}, {folder, "standards", all}}, "standards"},
		"a file and a folder":    {[][3]string{{file, "standards", text}, {file, "standards.x", text}, {folder, "standards", all}}, "standards"},
		"a folder before a file": {[][3]string{{folder, "standards", all}, {file, "standards.x", text}}, "standards.x"},
	} {
		h.setTree(t, "top", h.tree(t, "top", c.entries...))
		t.Run(name, func(t *testing.T) {
			refused(t, newGitSource(), h.address(t, "top"), "", fmt.Sprintf("the folder at its top is damaged: %q holds a slash, is there twice or is out of order", c.bad))
		})
	}
	// A folder comes where its name with a slash would.
	h.setTree(t, "top", h.tree(t, "top", [3]string{file, "standards.x", text}, [3]string{folder, "standards", all}))
	if l := readAt(t, h.address(t, "top"), ""); string(l.Files["standards/"+baseline]) != "a: 1\n" {
		t.Errorf("files %q", sortedKeys(l.Files))
	}

	// Below the top nothing is hidden, since git looks at every entry there.
	below := h.tree(t, "top", [3]string{file, "zz.png", text}, [3]string{folder, "urd", all}, [3]string{file, "a.md", text})
	deep := h.tree(t, "top", [3]string{file, "zz", text}, [3]string{folder, "guardrails", guardrails})
	h.setTree(t, "top", h.tree(t, "top", [3]string{folder, ".ygg", deep}, [3]string{folder, "standards", below}))
	want := []string{".ygg/guardrails/hierarchy.yaml", "standards/a.md", "standards/urd/a.md", "standards/urd/" + baseline}
	if l := readAt(t, h.address(t, "top"), ""); !slices.Equal(sortedKeys(l.Files), want) {
		t.Errorf("files %q", sortedKeys(l.Files))
	}
	below = h.tree(t, "top", [3]string{file, "a.md", text}, [3]string{file, "a.md", other})
	h.setTree(t, "top", h.tree(t, "top", [3]string{folder, "standards", below}))
	refused(t, newGitSource(), h.address(t, "top"), "", "holds standards/a.md twice")
}

// GIT_ALLOC_LIMIT is a variable for git's own tests: this one notices a git that does not know it.
func TestAMessageThatUnpacksTooLarge(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	const size = 80 << 20
	in := io.MultiReader(strings.NewReader("tree "+gitIn(t, h.dir("top"), nil, "rev-parse", "trunk^{tree}")+"\nauthor t <t@example.com> 1 +0000\ncommitter t <t@example.com> 1 +0000\n\n"),
		strings.NewReader(strings.Repeat("x", size)))
	commit := gitIn(t, h.dir("top"), in, "hash-object", "-t", "commit", "-w", "--stdin")
	gitIn(t, h.dir("top"), nil, "update-ref", "refs/heads/trunk", commit)
	refused(t, newGitSource(), h.address(t, "top"), "", "over limit 67108864")
}

// What git starts ends with the call, whether it holds git's output or not, and also when git itself has ended.
func TestNothingRunsOn(t *testing.T) {
	dir := t.TempDir()
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for name, c := range map[string]struct{ start, want string }{
		"git ends":                      {"sleep 20 >/dev/null 2>&1 & echo $! >pid; exit 0", ""},
		"git fails":                     {"sleep 20 >/dev/null 2>&1 & echo $! >pid; exit 1", "exit status 1"},
		"it holds the output":           {"sleep 20 & echo $! >pid; exit 0", "WaitDelay"},
		"in a session, with the output": {"setsid sleep 10 & exit 0", "WaitDelay"},
	} {
		t.Run(name, func(t *testing.T) {
			write(t, bin, "git", "#!/bin/sh\n"+c.start+"\n")
			if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
				t.Fatal(err)
			}
			os.Remove(filepath.Join(dir, "pid"))
			start := time.Now()
			s := newGitSource()
			s.timeout = 5 * time.Second
			_, err := s.run(t.Context(), call{dir: dir}, os.Environ(), "x")
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("error %v", err)
			}
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("it took %s", took)
			}
			text, err := os.ReadFile(filepath.Join(dir, "pid"))
			if err != nil {
				return // the one in a session of its own, which ends soon
			}
			stat := "/proc/" + strings.TrimSpace(string(text)) + "/stat"
			for range 100 { // a process that was killed is there until its parent has seen it
				if b, err := os.ReadFile(stat); err != nil || strings.Contains(string(b), ") Z ") {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Error("the child of git still runs")
		})
	}
}

// A path is one to compare with misplaced in its first folders only: a deep one would take the square of its depth.
func TestADeepPathIsCheap(t *testing.T) {
	path := strings.Repeat("A/", 2000) + "x"
	names := "100644 blob 1\t" + path + "\x00"
	if n := testing.AllocsPerRun(5, func() {
		if _, err := new(Level).list("", names); err != nil {
			t.Error(err)
		}
	}); n > 100 {
		t.Errorf("%v allocations for one path", n)
	}
}

func TestAFolderSaysItAll(t *testing.T) {
	for _, name := range []string{gitmodules, lintConfig, ".ygg/hierarchy.yaml"} {
		var l Level
		if _, err := l.list("", "120000 blob 1\t"+name+"/a\x00100644 blob 1\t"+name+"/b/c\x00"); err != nil {
			t.Fatal(err)
		}
		if len(l.Odd) != 1 || l.Odd[0].Path != name {
			t.Errorf("%s: %+v", name, l.Odd)
		}
	}
}

// The name of a file is text of the host.
func TestTheNameOfAFileInAMessage(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", files(map[string]string{"standards/a\u202e.md": strings.Repeat("x", 1<<20+1)}))
	refused(t, newGitSource(), h.address(t, "top"), "", `standards/a\u202e.md is larger than 1 MiB`)
}

func TestTheFetchTakesNoMore(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	h.commit(t, "top", layer("a: 2\n"))
	gitIn(t, h.dir("top"), nil, "tag", "old", "trunk~1")
	a := h.address(t, "top")
	trace := filepath.Join(t.TempDir(), "trace")
	config, err := os.OpenFile(os.Getenv("GIT_CONFIG_GLOBAL"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(config, "[fetch]\n\trecurseSubmodules = true\n[remote %q]\n\ttagOpt = --tags\n[trace2]\n\tnormalTarget = %s\n", a, trace)
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := newGitSource().read(t.Context(), dir, a, ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	there := gitIn(t, filepath.Join(dir, "git"), nil, "cat-file", "--batch-all-objects", "--batch-check")
	if n := strings.Count(there, " commit "); n != 1 {
		t.Errorf("%d commits", n)
	}
	if tags := gitIn(t, filepath.Join(dir, "git"), nil, "tag"); tags != "" {
		t.Errorf("tags %s", tags)
	}
	// Only the fetch reads the operator's settings, which ask here for a line for each command.
	calls, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(calls, []byte("cmd_name fetch")) || !bytes.Contains(calls, []byte("--no-recurse-submodules")) {
		t.Errorf("no fetch in\n%s", calls)
	}
	for _, command := range []string{"init", "rev-parse", "ls-tree", "cat-file"} {
		if bytes.Contains(calls, []byte("cmd_name "+command)) {
			t.Errorf("git %s read the operator's settings", command)
		}
	}
}

// git itself fails when a file does not come. This is for one that says no more than that the file is missing.
func TestAFileThatDoesNotCome(t *testing.T) {
	f := &layerFetch{gitSource: newGitSource(), dir: t.TempDir()}
	if _, err := f.local(t.Context(), "", "init", "-q", "--bare", "--template="); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("1", 40)
	if _, err := f.objects(t.Context(), []string{id}, []string{"standards/a.md"}, map[string]string{"standards/a.md": id}); err == nil || err.Error() != "the host did not send standards/a.md" {
		t.Errorf("error %v", err)
	}
}

// Git takes the buffer for a request at once, and many operators have set a large one.
func TestALargePostBuffer(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	config, err := os.OpenFile(os.Getenv("GIT_CONFIG_GLOBAL"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(config, "[http]\n\tpostBuffer = 524288000")
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	if l := readAt(t, h.address(t, "top"), ""); len(l.Files) != 5 {
		t.Errorf("files %q", sortedKeys(l.Files))
	}
}
