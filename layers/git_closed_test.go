package layers

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Every helper, password, header and server here is made up by the test, and so are the operator's settings: serve gives
// a HOME and a GIT_CONFIG_GLOBAL of its own. Where a test needs ssh, a stand-in is the only one on the path.

// set adds a value to the operator's settings.
func set(t *testing.T, key, value string) {
	t.Helper()
	if out, err := exec.Command("git", "config", "--file", os.Getenv("GIT_CONFIG_GLOBAL"), "--add", key, value).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v: %s", key, err, out)
	}
}

// program writes a shell script that can run, and returns its path.
func program(t *testing.T, path, text string) string {
	t.Helper()
	write(t, filepath.Dir(path), filepath.Base(path), "#!/bin/sh\n"+text)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func unset(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		t.Setenv(name, "") // so that the test puts it back
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// left is the text that programs left at the path, or "" when none ran.
func left(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(text)
}

func parse(t *testing.T, address string) schema.Address {
	t.Helper()
	a, err := schema.ParseAddress(address)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestTransports(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	plain := httptest.NewServer(h.Config.Handler)
	t.Cleanup(plain.Close)
	marker := filepath.Join(t.TempDir(), "marker")
	for _, name := range []string{"ext", "file", "http"} {
		set(t, "protocol."+name+".allow", "always")
	}
	set(t, "url.ext::sh -c touch% "+marker+"% #.insteadOf", "https://ext.example/")
	set(t, "url.file://"+h.root+"/.insteadOf", "https://file.example/")
	set(t, "url."+h.root+"/.insteadOf", "https://path.example/")
	set(t, "url."+plain.URL+"/.insteadOf", "https://http.example/")
	set(t, "url."+h.URL+"/.insteadOf", "https://https.example/")
	for _, name := range []string{"ext", "file", "path", "http"} {
		refused(t, newGitSource(), parse(t, "https://"+name+".example/org/top.git"), "", "git's settings lead this address to a transport that is not https or ssh")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a program ran")
	}
	if l := readAt(t, parse(t, "https://https.example/org/top.git"), ""); len(l.Files) == 0 {
		t.Error("a setting that leads to https is not used")
	}
}

func TestNothingOfALayerRuns(t *testing.T) {
	h := serve(t)
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	touch := program(t, filepath.Join(dir, "touch"), "echo \"$0 $*\" >>'"+marker+"'\ncat\n")
	for _, hook := range []string{"reference-transaction", "post-checkout", "post-index-change", "pre-auto-gc"} {
		program(t, filepath.Join(dir, "template/hooks", hook), "echo "+hook+" >>'"+marker+"'\n")
	}
	entries := layer("a: 1\n")
	entries[".gitattributes"] = entry{"", "* filter=x diff=x\n"}
	entries["standards/.gitattributes"] = entry{"", "* filter=x\n"}
	h.commit(t, "top", entries)
	checked := repository(t, "ours")

	for _, key := range []string{"filter.x.smudge", "filter.x.clean", "filter.x.process", "diff.x.textconv", "core.fsmonitor"} {
		set(t, key, touch)
	}
	set(t, "init.templateDir", filepath.Join(dir, "template"))
	for name, event := range map[string]string{`a "b" \ c`: "reference-transaction", "all.of": "post-index-change"} {
		set(t, "hook."+name+".command", touch)
		set(t, "hook."+name+".event", event)
		set(t, "hook."+name+".event", "reference-transaction")
	}
	set(t, "core.hooksPath", filepath.Join(dir, "template/hooks"))
	if l := readAt(t, h.address(t, "top"), ""); string(l.Files["standards/"+baseline]) != "a: 1\n" {
		t.Error("the file was not read")
	}

	// The repository that is checked may name programs in its own settings.
	write(t, checked, ".git/config", left(t, filepath.Join(checked, ".git/config"))+"[core]\n\tfsmonitor = "+touch+"\n\thooksPath = "+filepath.Join(dir, "template/hooks")+"\n")
	if out, err := newGitSource().index(t.Context(), checked, "ours"); err != nil || !strings.HasSuffix(string(out), "\tours\x00") {
		t.Errorf("index %q, %v", out, err)
	}
	if origin, err := newGitSource().origin(t.Context(), checked); err != nil || !slices.Equal(origin, []string{"https://host.example/org/ours.git"}) {
		t.Errorf("origin %q, %v", origin, err)
	}
	if text := left(t, marker); text != "" {
		t.Errorf("ran: %s", text)
	}
}

// wantsPassword asks for the password "word" of "me".
func wantsPassword(w http.ResponseWriter, r *http.Request) bool {
	if user, word, _ := r.BasicAuth(); user == "me" && word == "word" {
		return false
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
	w.WriteHeader(http.StatusUnauthorized)
	return true
}

func TestNobodyIsAsked(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	h.front.Store(front(wantsPassword))
	unset(t, "GIT_ASKPASS", "SSH_ASKPASS")
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	askpass := program(t, filepath.Join(dir, "askpass"), "echo asked >>'"+marker+"'\ncase \"$1\" in Username*) echo me;; *) echo word;; esac\n")
	a := h.address(t, "top")
	unread := func(t *testing.T) {
		t.Helper()
		_, err := newGitSource().Read(t.Context(), a, "")
		if err == nil || !strings.HasSuffix(err.Error(), ": the host wants a user and a password, and git's settings give none") {
			t.Errorf("error %v", err)
		}
	}
	unread(t)
	for _, name := range []string{"GIT_ASKPASS", "SSH_ASKPASS", "core.askPass"} {
		t.Run(name, func(t *testing.T) {
			if name == "core.askPass" {
				own := t.TempDir()
				write(t, own, "config", left(t, os.Getenv("GIT_CONFIG_GLOBAL")))
				t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(own, "config"))
				set(t, name, askpass)
			} else {
				t.Setenv(name, askpass)
			}
			unread(t)
			if left(t, marker) != "" {
				t.Error("the askpass program ran")
			}
			os.Remove(marker)
		})
	}

	told := filepath.Join(dir, "told")
	set(t, "credential.helper", program(t, filepath.Join(dir, "helper"),
		"echo \"$1 $(git config --type=bool credential.interactive)\" >>'"+told+"'\n[ \"$1\" = get ] && printf 'username=me\\npassword=word\\n'\nexit 0\n"))
	if l := readAt(t, a, ""); len(l.Files) == 0 {
		t.Error("no files")
	}
	if text := left(t, told); !strings.HasPrefix(text, "get false\n") {
		t.Errorf("the helper was told %q", text)
	}
}

// standIn writes an ssh that notes how it was called, and then serves the repository top.
func (h *host) standIn(t *testing.T, path, log string) string {
	t.Helper()
	return program(t, path, `{
echo "program $0"
for a in "$@"; do echo "arg $a"; done
echo "askpass ${SSH_ASKPASS+set} ${GIT_ASKPASS+set}"
echo "require $SSH_ASKPASS_REQUIRE"
echo "session $(cut -d ' ' -f 6,7 /proc/self/stat)"
if (: </dev/tty) 2>/dev/null; then echo tty; fi
echo end
} >>'`+log+`'
for a in "$@"; do [ "$a" = -G ] && exit 0; done
exec git upload-pack '`+h.dir("top")+`'
`)
}

func TestTheSshCommand(t *testing.T) {
	stat, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		t.Skip("no /proc, which tells the session")
	}
	session := strings.Fields(string(stat[strings.LastIndex(string(stat), ")")+1:]))[3]
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	gitIn(t, h.dir("top"), nil, "config", "uploadpack.allowAnySHA1InWant", "true") // git tells a plink of no newer protocol
	unset(t, "GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT")
	t.Setenv("SSH_ASKPASS", "/none")
	t.Setenv("GIT_ASKPASS", "/none")
	t.Setenv("SSH_ASKPASS_REQUIRE", "force")
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "bin")
	ssh := h.standIn(t, filepath.Join(bin, "ssh"), log)
	other := h.standIn(t, filepath.Join(dir, "a b/its_ssh"), log)
	quote := h.standIn(t, filepath.Join(dir, "a b/it's"), log)
	plink := h.standIn(t, filepath.Join(dir, "a b/plink"), log)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	config := left(t, os.Getenv("GIT_CONFIG_GLOBAL"))
	type values map[string]string
	for name, c := range map[string]struct {
		env, settings values
		program       string
		args          string // those that it starts with
		batch         bool
	}{
		"nothing set":              {nil, nil, ssh, "-o BatchMode=yes ", true},
		"core.sshCommand":          {nil, values{"core.sshCommand": "ssh -i /my/key"}, ssh, "-i /my/key -o BatchMode=yes ", true},
		"GIT_SSH_COMMAND is first": {values{"GIT_SSH_COMMAND": "ssh -i /its/key", "GIT_SSH": plink}, values{"core.sshCommand": "ssh -i /my/key"}, ssh, "-i /its/key -o BatchMode=yes ", true},
		"GIT_SSH is last":          {values{"GIT_SSH": other}, values{"core.sshCommand": "ssh -4"}, ssh, "-4 -o BatchMode=yes ", true},
		"GIT_SSH":                  {values{"GIT_SSH": other}, nil, other, "-o BatchMode=yes ", true},
		"GIT_SSH with a quote":     {values{"GIT_SSH": quote}, nil, quote, "-o BatchMode=yes ", true},
		"GIT_SSH, plink":           {values{"GIT_SSH": plink}, nil, plink, "git@host.example ", false},
		"a plink in a command":     {values{"GIT_SSH_COMMAND": "'" + plink + "' -batch"}, nil, plink, "-batch ", false},
		"GIT_SSH_VARIANT":          {values{"GIT_SSH_VARIANT": "simple"}, nil, ssh, "git@host.example ", false},
		"ssh.variant":              {nil, values{"ssh.variant": "putty"}, ssh, "git@host.example ", false},
		"GIT_SSH_VARIANT is first": {values{"GIT_SSH_VARIANT": "ssh", "GIT_SSH": plink}, values{"ssh.variant": "simple"}, plink, "-o BatchMode=yes ", true},
		"a path in quotes":         {values{"GIT_SSH_COMMAND": `"` + other + `" -4`}, nil, other, "-4 -o BatchMode=yes ", true},
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.RemoveAll(log); err != nil {
				t.Fatal(err)
			}
			write(t, dir, "config", config)
			t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "config"))
			for key, value := range c.settings {
				set(t, key, value)
			}
			for key, value := range c.env {
				t.Setenv(key, value)
			}
			if l := readAt(t, parse(t, "ssh://git@host.example/org/top.git"), ""); len(l.Files) == 0 {
				t.Error("no files")
			}
			calls := strings.SplitAfter(left(t, log), "end\n")
			if len(calls) < 2 {
				t.Error("it did not run")
			}
			for _, call := range calls[:len(calls)-1] {
				var args []string
				for line := range strings.Lines(call) {
					line = strings.TrimSuffix(line, "\n")
					if arg, ok := strings.CutPrefix(line, "arg "); ok {
						args = append(args, arg)
					}
					if its, ok := strings.CutPrefix(line, "session "); ok {
						if id, tty, _ := strings.Cut(its, " "); id == session || tty != "0" {
							t.Errorf("session %s with terminal %s, and the test has %s", id, tty, session)
						}
					}
				}
				if got := strings.Join(args, " "); !strings.HasPrefix(got, c.args) || strings.Contains(got, "-o BatchMode=yes -o ForwardAgent=no ") != c.batch {
					t.Errorf("arguments %q", args)
				}
				for _, want := range []string{"program " + c.program + "\n", "askpass  \n", "require never\n"} {
					if !strings.Contains(call, want) {
						t.Errorf("no %q in\n%s", want, call)
					}
				}
				if strings.Contains(call, "\ntty\n") {
					t.Error("it can open the terminal")
				}
			}
		})
	}
}

func TestHeadersAndCookies(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	var mu sync.Mutex
	var saw []string
	h.front.Store(front(func(_ http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		saw = append(saw, fmt.Sprintf("%s|%s|%s", r.Header.Get("X-All"), r.Header.Get("X-Own"), r.Header.Get("Cookie")))
		return false
	}))
	seen := func(want string) {
		t.Helper()
		mu.Lock()
		saw = nil
		mu.Unlock()
		readAt(t, h.address(t, "top"), "")
		mu.Lock()
		defer mu.Unlock()
		if len(saw) == 0 {
			t.Error("no request")
		}
		for _, s := range saw {
			if s != want {
				t.Errorf("the server saw %q, want %q", s, want)
			}
		}
	}
	dir := t.TempDir()
	write(t, dir, "cookies", "127.0.0.1\tFALSE\t/\tFALSE\t0\tname\tvalue\n")
	set(t, "http.extraHeader", "X-All: 1")
	set(t, "http.cookieFile", filepath.Join(dir, "cookies"))
	seen("||")
	set(t, "http.https://other.example/.extraHeader", "X-Own: 2")
	seen("||")
	// A host with a header of its own gets the one for every host too: git has no way to clear that one alone (R13).
	set(t, "http."+h.URL+"/.extraHeader", "X-Own: 2")
	seen("1|2|")
}

func TestNoRedirect(t *testing.T) {
	other := serve(t)
	other.commit(t, "top", layer("a: 1\n"))
	var asked atomic.Bool
	other.front.Store(front(func(http.ResponseWriter, *http.Request) bool { asked.Store(true); return false }))
	h := serve(t) // its settings are the ones that count
	h.commit(t, "top", layer("a: 1\n"))
	set(t, "http.sslVerify", "false") // for the certificate of the other one
	// An operator may have opened it for one host or address, which weighs more than a setting for every host.
	set(t, "http.followRedirects", "true")
	set(t, "http."+h.URL+"/.followRedirects", "true")
	set(t, "http."+h.URL+"/org/from.git.followRedirects", "true")
	set(t, "http."+h.URL+"/org/from.git/.followRedirects", "true")
	set(t, "url."+h.URL+"/.insteadOf", "https://short.example/")
	set(t, "url.https://me:word@"+strings.TrimPrefix(h.URL, "https://")+"/.insteadOf", "https://user.example/")
	const want = "the host redirects this address, and no redirect is followed. Write the address it leads to; often it is this one with .git at the end"
	for _, code := range []int{301, 302, 303, 307, 308} {
		for _, to := range []string{h.URL, other.URL} {
			h.front.Store(front(func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasPrefix(r.URL.Path, "/org/from") {
					return false
				}
				w.Header().Set("Location", to+"/org/top.git/info/refs?"+r.URL.RawQuery)
				w.WriteHeader(code)
				return true
			}))
			for _, address := range []string{h.URL + "/org/from.git", h.URL + "/org/from=x.git", "https://short.example/org/from.git", "https://user.example/org/from.git"} {
				if _, err := newGitSource().Read(t.Context(), parse(t, address), ""); err == nil || err.Error() != address+": "+want {
					t.Errorf("%d: error %v", code, err)
				}
			}
		}
	}
	if asked.Load() {
		t.Error("the second host was asked")
	}
}

// snapshot is the text of every file below a folder.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		text, err := os.ReadFile(path)
		all[path] = string(text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// repository makes a repository with one file in its index and a remote, and returns its folder.
func repository(t *testing.T, file string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, file, "x")
	gitDir := filepath.Join(dir, ".git")
	gitIn(t, gitDir, nil, "init", "-q", "--template=")
	gitIn(t, gitDir, nil, "--work-tree="+dir, "add", "--", filepath.Join(dir, file))
	gitIn(t, gitDir, nil, "config", "remote.origin.url", "https://host.example/org/"+file+".git")
	return dir
}

func TestTheCallersRepositoryIsUntouched(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	theirs, checked := repository(t, "theirs"), repository(t, "ours")
	before := snapshot(t, theirs)
	for name, path := range map[string]string{"GIT_DIR": "", "GIT_COMMON_DIR": "", "GIT_INDEX_FILE": "index", "GIT_OBJECT_DIRECTORY": "objects", "GIT_CONFIG": "config", "GIT_SHALLOW_FILE": "shallow"} {
		t.Setenv(name, filepath.Join(theirs, ".git", path))
	}
	t.Setenv("GIT_WORK_TREE", theirs)
	t.Setenv("GIT_PREFIX", "x/")
	if l := readAt(t, h.address(t, "top"), ""); len(l.Files) == 0 {
		t.Error("no files")
	}
	if origin, err := newGitSource().origin(t.Context(), checked); err != nil || !slices.Equal(origin, []string{"https://host.example/org/ours.git"}) {
		t.Errorf("origin %q, %v", origin, err)
	}
	// The one call that needs the index of a commit in the making.
	if out, err := newGitSource().index(t.Context(), checked); err != nil || !strings.HasSuffix(string(out), "\ttheirs\x00") {
		t.Errorf("index %q, %v", out, err)
	}
	after := snapshot(t, theirs)
	for path, text := range before {
		if after[path] != text {
			t.Errorf("%s changed", path)
		}
	}
	if len(after) != len(before) {
		t.Errorf("%d files, and %d before", len(after), len(before))
	}
}

func TestAFolderOfAnotherOwner(t *testing.T) {
	serve(t)
	dir, bare := repository(t, "ours"), repository(t, "x")
	gitIn(t, filepath.Join(bare, ".git"), nil, "config", "--unset", "remote.origin.url")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	unset(t, "GIT_INDEX_FILE", "GIT_DIR")
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	if out, err := exec.Command("git", "-C", dir, "ls-files").CombinedOutput(); err == nil {
		t.Fatalf("git reads the folder without more: %s", out)
	}
	for _, at := range []string{dir, link} {
		if out, err := newGitSource().index(t.Context(), at); err != nil || !strings.HasSuffix(string(out), "\tours\x00") {
			t.Errorf("index %q, %v", out, err)
		}
		if origin, err := newGitSource().origin(t.Context(), at); err != nil || !slices.Equal(origin, []string{"https://host.example/org/ours.git"}) {
			t.Errorf("origin %q, %v", origin, err)
		}
	}
	set(t, "remote.origin.url", "https://host.example/org/theirs.git") // no setting of the operator counts here
	if origin, err := newGitSource().origin(t.Context(), bare); err != nil || len(origin) != 0 {
		t.Errorf("with no remote: %q, %v", origin, err)
	}
	if _, err := newGitSource().origin(t.Context(), t.TempDir()); err == nil {
		t.Error("a folder in no repository has an origin")
	}
}

func TestTheEnvironment(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	checked := repository(t, "ours")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	names := "CLAUDE_CODE_OAUTH_TOKEN OPENROUTER_API_KEY YGG_TRACKER_TOKEN HOME ANOTHER_TOKEN"
	for _, name := range strings.Fields(names) {
		if name != "HOME" { // serve gave one
			t.Setenv(name, "made up")
		}
	}
	// Each git notes which of the names it has, and no value.
	program(t, filepath.Join(dir, "bin/git"), "{ for n in "+names+"; do if printenv \"$n\" >/dev/null; then printf '%s ' \"$n\"; fi; done; echo; } >>'"+log+"'\nexec '"+git+"' \"$@\"\n")
	t.Setenv("PATH", filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
	calls := 0
	for what, call := range map[string]func() error{
		"read":    func() error { readAt(t, h.address(t, "top"), ""); return nil },
		"index":   func() error { _, err := newGitSource().index(t.Context(), checked); return err },
		"tracked": func() error { _, _, err := newGitSource().tracked(t.Context(), checked, "x"); return err },
		"origin":  func() error { _, err := newGitSource().origin(t.Context(), checked); return err },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", what, err)
		}
		n := strings.Count(left(t, log), "\n")
		if n == calls {
			t.Errorf("%s calls no git", what)
		}
		calls = n
	}
	for line := range strings.Lines(left(t, log)) {
		if got := strings.TrimSpace(line); got != "HOME ANOTHER_TOKEN" {
			t.Errorf("git has %s", got)
		}
	}
}

func TestNoPasswordInAMessage(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	host := strings.TrimPrefix(h.URL, "https://")
	for name, address := range map[string]string{
		"both": "https://me:hunter%40two@" + host, "token": "https://hunter-token@" + host, "twice": "https://me:hunter@two@" + host, "helper": "https::https://me:hunter@" + host,
		"slash": "https://127.0.0.1:hunter/two@" + host, "nowhere": "https://me:hunter@127.0.0.1:1", "ftp": "ftp://me:hunter@" + host,
	} {
		set(t, "url."+address+"/.insteadOf", "https://"+name+".example/")
	}
	check := func(name, path string) {
		t.Helper()
		_, err := newGitSource().Read(t.Context(), parse(t, "https://"+name+".example/org/"+path), "")
		if err == nil {
			t.Errorf("%s was read", name)
		} else if strings.Contains(err.Error(), "hunter") {
			t.Errorf("error %q", err)
		}
	}
	for _, name := range []string{"both", "token", "twice", "slash", "nowhere", "ftp", "helper"} {
		check(name, "gone.git")
	}
	set(t, "url.ssh://git@none.invalid/.insteadOf", "https://ssh.example/")
	t.Setenv("GIT_SSH_COMMAND", "exit 1; :")
	refused(t, newGitSource(), parse(t, "https://ssh.example/org/top.git"), "", "https://ssh.example/org/top.git: the fetch failed")
	h.front.Store(front(wantsPassword))
	for _, name := range []string{"both", "token", "twice"} {
		check(name, "top.git")
	}
	// Nor does a call of the check hold it among its arguments. The https program that git starts itself does.
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	program(t, filepath.Join(bin, "sh"), "printf '%s\\n' \"$*\" >>'"+filepath.Join(bin, "args")+"'\nexec '"+sh+"' \"$@\"\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	check("both", "gone.git")
	if text := left(t, filepath.Join(bin, "args")); !strings.Contains(text, "fetch") || strings.Contains(text, "hunter") {
		t.Errorf("the arguments: %s", text)
	}
}

func TestObjectNamesOfSHA256(t *testing.T) {
	h := serve(t)
	dir := h.dir("wide")
	gitIn(t, dir, nil, "init", "-q", "--bare", "--template=", "-b", "trunk", "--object-format=sha256")
	gitIn(t, dir, strings.NewReader("commit refs/heads/trunk\ncommitter t <t@example.com> 1 +0000\ndata 0\n"), "fast-import", "--quiet")
	const want = ": its object names are SHA-256, and only a repository with SHA-1 names is read"
	refused(t, newGitSource(), h.address(t, "wide"), "", want)
	refused(t, newGitSource(), h.address(t, "wide"), gitIn(t, dir, nil, "rev-parse", "trunk"), want)
}

// Variables that change where git looks or what a name means do not count, and those that only make it talk do no harm.
func TestVariablesOfTheCaller(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	checked := repository(t, "ours")
	for name, value := range map[string]string{"GIT_CONFIG_COUNT": "x", "GIT_CONFIG_PARAMETERS": "x", "GIT_ALTERNATE_OBJECT_DIRECTORIES": t.TempDir(),
		"GIT_OBJECT_DIRECTORY": t.TempDir(), "GIT_GLOB_PATHSPECS": "1", "GIT_NOGLOB_PATHSPECS": "1", "GIT_ICASE_PATHSPECS": "1", "GIT_TRACE": "1", "GIT_TRACE_SETUP": "1", "GIT_TRACE_PACKET": "1"} {
		t.Setenv(name, value)
	}
	if l := readAt(t, h.address(t, "top"), ""); len(l.Files) != 5 {
		t.Errorf("files %q", sortedKeys(l.Files))
	}
	refused(t, newGitSource(), h.address(t, "gone"), "", "the host has no such repository, or does not show it")
	for path, want := range map[string]int{"ours": 1, "OURS": 0, "our*": 0, ":(top)ours": 0} {
		if out, err := newGitSource().index(t.Context(), checked, path); err != nil || strings.Count(string(out), "\x00") != want {
			t.Errorf("%s: %q, %v", path, out, err)
		}
	}
}

// An operator may ask git to check each object that comes. That refuses a link which the check would report.
func TestAFetchThatChecksObjects(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	h.commit(t, "link", map[string]entry{gitmodules: {linkMode, "x"}, "standards/a.md": {"", "x"}})
	set(t, "transfer.fsckObjects", "true")
	if l := readAt(t, h.address(t, "top"), ""); len(l.Files) != 5 {
		t.Errorf("files %q", sortedKeys(l.Files))
	}
	refused(t, newGitSource(), h.address(t, "link"), "", "git's setting fsckObjects refuses an object of this repository")
}

func TestAPostBufferForTheHost(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	a := h.address(t, "top")
	for _, of := range []string{h.URL, h.URL + "/", a.String()} {
		set(t, "http."+of+".postBuffer", "524288000")
		if l := readAt(t, a, ""); len(l.Files) != 5 {
			t.Errorf("files %q", sortedKeys(l.Files))
		}
	}
}

// git takes an insteadOf for the start of a text, so that one with no / at its end also counts for a longer host or port.
func TestARewriteThatEndsInTheHost(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	_, port, _ := strings.Cut(strings.TrimPrefix(h.URL, "https://"), ":")
	var mu sync.Mutex
	var locked atomic.Bool
	var saw []string // the user and the password of each request
	h.front.Store(front(func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		user, word, _ := r.BasicAuth()
		saw = append(saw, user+":"+word+"@"+r.Host)
		if user+word != "" || !locked.Load() {
			return false
		}
		return wantsPassword(w, r) // git sends what it has only when it is asked
	}))
	config := left(t, os.Getenv("GIT_CONFIG_GLOBAL"))
	const refusal = `git's setting insteadOf = "%s" lets this address choose the host that a user or a password goes to. Write it for one host, and end both sides with a /`
	evil := "https://github.example.evil.test:" + port + "/org/top.git"
	good := "https://github.example:" + port + "/org/top.git"
	type rewrite struct{ base, value string }
	for name, c := range map[string]struct {
		rewrites []rewrite
		address  string
		want     string // the refusal with the value; "" when it is read
	}{
		"a longer host":              {[]rewrite{{"https://x:TOKEN@github.example", "https://github.example"}}, evil, refusal},
		"in the middle of a name":    {[]rewrite{{"https://x:TOKEN@git", "https://git"}}, good, refusal},
		"no port against a port":     {[]rewrite{{"https://x:TOKEN@github.example", "https://github.example"}}, good, refusal},
		"a colon alone":              {[]rewrite{{"https://x:TOKEN@github.example:", "https://github.example:"}}, good, refusal},
		"a longer port":              {[]rewrite{{"https://x:TOKEN@github.example:" + port[:2], "https://github.example:" + port[:2]}}, good, refusal},
		"the longest one counts":     {[]rewrite{{"https://x:TOKEN@github.example:" + port + "/", "https://github.example:" + port + "/"}, {"https://x:TOKEN@github", "https://github"}}, good, ""},
		"the longest is the bad one": {[]rewrite{{"https://x:TOKEN@github", "https://github"}, {"https://", "https://"}}, evil, refusal},
		"every host":                 {[]rewrite{{"https://x:TOKEN@", "https://"}}, evil, refusal},
		"every host, a token":        {[]rewrite{{"https://TOKEN@", "https://"}}, evil, refusal},
		"nothing at all":             {[]rewrite{{"https://x:TOKEN@", ""}}, evil, refusal},
		"ssh":                        {[]rewrite{{"https://x:TOKEN@github.example", "ssh://git@github.example"}}, "ssh://git@github.example.evil.test:" + port + "/org/top.git", refusal},
		"ssh, the user alone":        {[]rewrite{{"https://x:TOKEN@", "ssh://git@"}}, "ssh://git@github.example.evil.test:" + port + "/org/top.git", refusal},
		"ssh, in the user":           {[]rewrite{{"https://x:TOKEN@", "ssh://gi"}}, "ssh://git@github.example.evil.test:" + port + "/org/top.git", refusal},
		"git@":                       {[]rewrite{{"https://x:TOKEN@github.example", "git@github.example"}}, "git@github.example.evil.test:org/top.git", refusal},
		"no / in the place of one":   {[]rewrite{{"https://x:TOKEN@github.example", "https://mirrored.example/"}}, "https://mirrored.example/.evil.test:" + port + "/org/top.git", refusal},
		"git@, the same":             {[]rewrite{{"https://x:TOKEN@github.example", "git@mirrored.example:"}}, "git@mirrored.example:.evil.test:" + port + "/org/top.git", refusal},
		"the whole host":             {[]rewrite{{"https://x:TOKEN@github.example:" + port, "https://github.example:" + port}}, good, ""},
		"git@ and the whole host":    {[]rewrite{{"https://x:TOKEN@github.example:" + port + "/", "git@github.example:"}}, "git@github.example:org/top.git", ""},
		"a part of the path":         {[]rewrite{{"https://x:TOKEN@github.example:" + port + "/or", "https://github.example:" + port + "/or"}}, good, ""},
		"a mirror of every host":     {[]rewrite{{"https://github.example:" + port + "/", "https://mirrored.example/"}, {"https://x:TOKEN@github.example:" + port + "/", "https://"}}, "https://org/top.git", ""},
		"another case":               {[]rewrite{{"https://x:TOKEN@github.example", "https://GitHub.example"}}, evil, "-"},
		"two of one length":          {[]rewrite{{"https://github.example:" + port + "/", "https://a.example/"}, {"https://x:TOKEN@github.example:" + port + "/none/", "https://a.example/"}}, "https://a.example/org/top.git", "-"},
	} {
		t.Run(name, func(t *testing.T) {
			own := t.TempDir()
			write(t, own, "config", config)
			t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(own, "config"))
			set(t, "http.sslVerify", "false")
			for _, host := range []string{"github.example", "github.example.evil.test"} {
				set(t, "http.curloptResolve", host+":"+port+":127.0.0.1")
			}
			for _, r := range c.rewrites {
				set(t, "url."+r.base+".insteadOf", r.value)
			}
			mu.Lock()
			saw = nil
			mu.Unlock()
			a, err := schema.ParseRemote(c.address, schema.Address{})
			if err != nil {
				t.Fatal(err)
			}
			token := c.want == ""
			locked.Store(c.want != "-")
			if c.want == "" || c.want == "-" {
				if l := readAt(t, a, ""); len(l.Files) != 5 {
					t.Errorf("files %q", sortedKeys(l.Files))
				}
			} else {
				longest := ""
				for _, r := range c.rewrites {
					if strings.HasPrefix(c.address, r.value) && len(r.value) > len(longest) {
						longest = r.value
					}
				}
				longest = strings.Replace(longest, "ssh://git@", "ssh://", 1) // no message holds a user
				_, err := newGitSource().Read(t.Context(), a, "")
				if want := c.address + ": " + fmt.Sprintf(c.want, longest); err == nil || err.Error() != want {
					t.Errorf("error %v\nwant  %s", err, want)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if refused := !token && c.want != "-"; refused != (len(saw) == 0) {
				t.Errorf("requests: %q", saw)
			}
			for _, s := range saw {
				if strings.Contains(s, "TOKEN") && !strings.HasSuffix(s, "@github.example:"+port) || !token && strings.Contains(s, "TOKEN") {
					t.Errorf("sent %s", s)
				}
			}
		})
	}
}

// A setting for the same address with the user in it weighs more than one without.
func TestNoRedirectForAUser(t *testing.T) {
	other := serve(t)
	var asked atomic.Bool
	other.front.Store(front(func(http.ResponseWriter, *http.Request) bool { asked.Store(true); return false }))
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	host := strings.TrimPrefix(h.URL, "https://")
	set(t, "http.sslVerify", "false")
	for _, path := range []string{"", "/", "/org/top.git", "/org/top.git/"} {
		for _, user := range []string{"", "me@", "a%40b@"} {
			set(t, "http.https://"+user+host+path+".followRedirects", "true")
			set(t, "http.https://"+user+host+path+".postBuffer", "524288000")
		}
	}
	set(t, "url.https://me:hunter@"+host+"/.insteadOf", "https://me.example/")
	set(t, "url.https://a%40b:hunter@"+host+"/.insteadOf", "https://encoded.example/")
	for _, name := range []string{"me", "encoded"} {
		dir := t.TempDir()
		a := parse(t, "https://"+name+".example/org/top.git")
		h.front.Store(front(func(http.ResponseWriter, *http.Request) bool { return false }))
		if _, err := newGitSource().read(t.Context(), dir, a, ""); err != nil {
			t.Error(err)
		}
		for path, text := range snapshot(t, dir) {
			if strings.Contains(text, "hunter") {
				t.Errorf("%s holds the password", path)
			}
		}
		h.front.Store(front(func(w http.ResponseWriter, r *http.Request) bool {
			w.Header().Set("Location", other.URL+r.URL.String())
			w.WriteHeader(http.StatusFound)
			return true
		}))
		refused(t, newGitSource(), a, "", "the host redirects this address")
	}
	if asked.Load() {
		t.Error("the second host was asked")
	}
}

// A host may name another place for a part of what it sends, and an operator may have allowed that, or have named one.
func TestNoSecondHost(t *testing.T) {
	other := serve(t)
	var asked atomic.Bool
	other.front.Store(front(func(http.ResponseWriter, *http.Request) bool { asked.Store(true); return false }))
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	// A host sends such a place only to a git that says that it takes one.
	var offered atomic.Bool
	h.front.Store(front(func(_ http.ResponseWriter, r *http.Request) bool {
		body, err := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		text := body
		if z, zErr := gzip.NewReader(bytes.NewReader(body)); zErr == nil {
			text, err = io.ReadAll(z)
		}
		if err != nil || bytes.Contains(text, []byte("packfile-uris")) || bytes.Contains(text, []byte("command=bundle-uri")) {
			offered.Store(true)
		}
		return false
	}))
	set(t, "http.sslVerify", "false")
	dir := h.dir("top")
	blob := gitIn(t, dir, nil, "rev-parse", "trunk:standards/"+baseline)
	gitIn(t, dir, nil, "config", "uploadpack.blobPackfileUri", blob+" "+strings.Repeat("1", 40)+" "+other.URL+"/pack")
	gitIn(t, dir, nil, "config", "uploadpack.advertiseBundleURIs", "true")
	gitIn(t, dir, nil, "config", "bundle.version", "1")
	gitIn(t, dir, nil, "config", "bundle.mode", "any")
	gitIn(t, dir, nil, "config", "bundle.x.uri", other.URL+"/bundle")
	for _, c := range [][2]string{{"fetch.uriProtocols", "https"}, {"transfer.bundleURI", "true"}, {"fetch.bundleURI", other.URL + "/mine"}} {
		t.Run(c[0], func(t *testing.T) {
			set(t, c[0], c[1])
			asked.Store(false)
			if l, err := newGitSource().Read(t.Context(), h.address(t, "top"), ""); err != nil || len(l.Files) != 5 {
				t.Errorf("files %q, error %v", sortedKeys(l.Files), err)
			}
			if asked.Load() || offered.Load() {
				t.Errorf("the second host was asked: %t, git takes one: %t", asked.Load(), offered.Load())
			}
		})
	}
}

func TestWhoChoosesTheHost(t *testing.T) {
	const path = "a/b.git"
	for _, c := range []struct {
		address, value, base string
		want                 bool
	}{
		{"https://h.example/" + path, "https://h.example/", "https://x:T@h.example/", false},
		{"https://h.example/" + path, "https://h.example", "https://x:T@h.example", false},
		{"https://h.example/" + path, "https://", "ssh://git@", false}, // a common one, and no password
		{"https://h.example/" + path, "https://", "git@", false},       // leads to a path, which is refused as such
		{"https://h.example/" + path, "https://", "https://T@", true},
		{"https://h.example/" + path, "https://", "https://mirror.example/", false},
		{"https://h.example/.evil.test/" + path, "https://h.example/", "https://other.example", true},
		{"https://h.example/.evil.test/" + path, "https://h.example/", "git@other.example", true},
		{"https://h.example/" + path, "https://h.example/", "git@other.example:", false},
		{"https://h.example/" + path, "https://h.example/", "/srv/", false},
		{"https://h.example:8443/" + path, "https://h.example", "https://h.example", true},
		{"https://h.example:8443/" + path, "https://h.example:84", "https://h.example:84", true},
		{"ssh://git@h.example/" + path, "ssh://git@", "ssh://me@", false},
		{"ssh://git@h.example/" + path, "ssh://gi", "ssh://me@g", false},
		{"ssh://git@h.example/" + path, "ssh://git@h", "ssh://me@h", true},
		{"ssh://h.example/" + path, "ssh://", "ssh://me@", false},
		{"git@h.example:" + path, "git@h.example:", "https://x:T@h.example/", false},
		{"git@h.example:/" + path, "git@h.example:", "https://x:T@h.example", false},
		{"git@h.example:" + path, "git@h.example", "ssh.example", true},
		{"git@h.example:" + path, "git@h", "git@h", true},
	} {
		if got := choosesTheHost(c.address, c.value, c.base+strings.TrimPrefix(c.address, c.value)); got != c.want {
			t.Errorf("%+v: %t", c, got)
		}
	}
}

// git reads https:: before an address as the name of the program that fetches it, and takes the rest as it stands.
func TestARewriteThatNamesAProgram(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	host := strings.TrimPrefix(h.URL, "https://")
	var asked atomic.Bool
	h.front.Store(front(func(http.ResponseWriter, *http.Request) bool { asked.Store(true); return false }))
	config := left(t, os.Getenv("GIT_CONFIG_GLOBAL"))
	for _, r := range [][3]string{
		{"url.https::https://x:TOK@.insteadOf", "https://", h.URL + "/org/top.git"},
		{"url.https::https://x:TOK@" + host + "/.insteadOf", "https://h.example/", "https://h.example/org/top.git"},
		{"url.HTTPS::https://" + host + "/.insteadOf", "https://h.example/", "https://h.example/org/top.git"},
		{"url.ssh::ssh://" + host + "/.insteadOf", "https://h.example/", "https://h.example/org/top.git"},
		{"url.https::.insteadOf", "", h.URL + "/org/top.git"},
		{"remote." + h.URL + "/org/top.git.url", "https::" + h.URL + "/org/top.git", h.URL + "/org/top.git"},
	} {
		own := t.TempDir()
		write(t, own, "config", config)
		t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(own, "config"))
		set(t, r[0], r[1])
		refused(t, newGitSource(), parse(t, r[2]), "", "git's settings turn this address into one that starts with https:: or ssh::, which the check does not take. Write it there without that word")
	}
	if asked.Load() {
		t.Error("the host was asked")
	}
}

func TestNoRedirectOnIPv6(t *testing.T) {
	listener, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here")
	}
	other := serve(t)
	var asked atomic.Bool
	other.front.Store(front(func(http.ResponseWriter, *http.Request) bool { asked.Store(true); return false }))
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	var moved atomic.Bool
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if moved.Load() {
			w.Header().Set("Location", other.URL+r.URL.String())
			w.WriteHeader(http.StatusFound)
			return
		}
		h.Config.Handler.ServeHTTP(w, r)
	}))
	server.Listener.Close()
	server.Listener = listener
	server.StartTLS()
	t.Cleanup(server.Close)
	host := listener.Addr().String()
	config := left(t, os.Getenv("GIT_CONFIG_GLOBAL")) + "[http]\n\tsslVerify = false\n[url \"https://me:PW@" + host + "/\"]\n\tinsteadOf = https://six.example/\n"
	a := parse(t, "https://six.example/org/top.git")
	for _, key := range []string{"https://" + host, "https://me@" + host, "https://" + host + "/org/top.git", "https://me@" + host + "/org/top.git"} {
		own := t.TempDir()
		write(t, own, "config", config)
		t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(own, "config"))
		set(t, "http."+key+".followRedirects", "true")
		moved.Store(false)
		readAt(t, a, "")
		moved.Store(true)
		refused(t, newGitSource(), a, "", "the host redirects this address")
	}
	if asked.Load() {
		t.Error("the second host was asked")
	}
}

const failed = "the fetch failed. To see what the host says, run: git ls-remote '%s'"

// No word of a host reaches a message, whether it comes in git's own line or, over ssh, on the standard error.
func TestNoWordOfAHostInAMessage(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	a := h.address(t, "top")
	line := func(text string) string { return fmt.Sprintf("%04x%s", len(text)+4, text) }
	const service = "001e# service=git-upload-pack\n0000"
	for name, body := range map[string]string{
		"an error":           service + line("ERR EVIL\nfatal: EVIL\n::error::EVIL"),
		"a length":           service + "EVIL",
		"a line":             service + line("version 2\n") + line("EVIL"),
		"a format":           service + line("version 2\n") + line("ls-refs\n") + line("fetch=shallow filter\n") + line("object-format=EVIL\n") + "0000",
		"an older protocol":  service + line("EVIL\n") + "0000",
		"no protocol at all": "EVIL",
	} {
		h.front.Store(front(func(w http.ResponseWriter, _ *http.Request) bool {
			w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
			fmt.Fprint(w, body)
			return true
		}))
		if _, err := newGitSource().Read(t.Context(), a, ""); err == nil || err.Error() != a.String()+": "+fmt.Sprintf(failed, a) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A good start, and then other words in the place of the names or of the files.
	for _, command := range []string{"command=ls-refs", "command=fetch"} {
		h.front.Store(front(func(w http.ResponseWriter, r *http.Request) bool {
			body, err := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if err != nil || !bytes.Contains(body, []byte(command)) {
				return false
			}
			w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
			fmt.Fprint(w, line("EVIL words\n")+"0000")
			return true
		}))
		if _, err := newGitSource().Read(t.Context(), a, ""); err == nil || err.Error() != a.String()+": "+fmt.Sprintf(failed, a) {
			t.Errorf("%s: %v", command, err)
		}
	}

	over := parse(t, "ssh://git@h.example/it's/$(x)/top.git")
	for _, says := range []string{"EVIL sentence", "fatal: EVIL", "remote: EVIL", "error: object 1: EVIL"} {
		t.Setenv("GIT_SSH_COMMAND", program(t, filepath.Join(t.TempDir(), "ssh"), "echo '"+says+"' >&2; exit 1\n"))
		if _, err := newGitSource().Read(t.Context(), over, ""); err == nil || err.Error() != over.String()+`: the fetch failed. To see what the host says, run: git ls-remote 'ssh://git@h.example/it'\''s/$(x)/top.git'` {
			t.Errorf("%s: %v", says, err)
		}
	}
	// It may choose one of the check's own sentences, and add nothing to it.
	t.Setenv("GIT_SSH_COMMAND", program(t, filepath.Join(t.TempDir(), "ssh"), "echo \"fatal: unable to access 'EVIL': Could not resolve host: EVIL\" >&2; exit 1\n"))
	if _, err := newGitSource().Read(t.Context(), over, ""); err == nil || err.Error() != over.String()+": the name of the host is not known" {
		t.Errorf("error %v", err)
	}
}

func TestWhatAFailedFetchSays(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	says := func(a schema.Address, want string) {
		t.Helper()
		if _, err := newGitSource().Read(t.Context(), a, ""); err == nil || err.Error() != a.String()+": "+want {
			t.Errorf("error %v\nwant  %s: %s", err, a, want)
		}
	}
	closed := httptest.NewServer(nil)
	closed.Close()
	says(parse(t, strings.Replace(closed.URL, "http:", "https:", 1)+"/org/top.git"), "no connection to the host")
	says(h.address(t, "gone"), "the host has no such repository, or does not show it")
	h.front.Store(front(func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	}))
	says(h.address(t, "top"), "the host answered with the HTTP status 503")
	h.front.Store(front(wantsPassword))
	says(h.address(t, "top"), "the host wants a user and a password, and git's settings give none")
	config := left(t, os.Getenv("GIT_CONFIG_GLOBAL"))
	set(t, "credential.helper", "!f() { echo username=me; echo password=hunter; }; f")
	says(h.address(t, "top"), "the host does not take the user or the password that git's settings give")
	write(t, filepath.Dir(os.Getenv("GIT_CONFIG_GLOBAL")), "config", strings.Replace(config, "sslCAInfo", "x", 1))
	says(h.address(t, "top"), "the certificate of the host is not trusted")

	// The lines of git 2.39 and 2.56, of curl and of ssh that no server on this machine brings about.
	for line, want := range map[string]string{
		"fatal: unable to access 'https://h/x/': Could not resolve host: h":                                              "the name of the host is not known",
		"ssh: Could not resolve hostname h: Name or service not known\nfatal: Could not read from remote repository.":    "the name of the host is not known",
		"ssh: connect to host h port 22: Connection refused\r\nfatal: Could not read from remote repository.":            "no connection to the host",
		"fatal: unable to access 'https://h/x/': Failed to connect to h port 443 after 9 ms: Couldn't connect to server": "no connection to the host",
		"ssh: connect to host h port 22: No route to host":                                                               "no connection to the host",
		"ssh: connect to host h port 22: Connection timed out":                                                           "the host did not answer in time",
		"fatal: unable to access 'https://h/x/': Failed to connect to h port 443 after 134000 ms: Connection timed out":  "the host did not answer in time",
		"Host key verification failed.\r\nfatal: Could not read from remote repository.":                                 "the ssh key of the host is not known here, or it is another one than before",
		"git@h: Permission denied (publickey).\r\nfatal: Could not read from remote repository.":                         "the host does not take the ssh key or the user",
		"fatal: could not read Username for 'https://h': terminal prompts disabled":                                      "the host wants a user and a password, and git's settings give none",
		"error: cannot run nossh: No such file or directory\nfatal: unable to fork":                                      "git cannot start the ssh program",
		"git: 'remote-https' is not a git command. See 'git --help'.":                                                    "the git of this machine has no https",
		"error: Server does not allow request for unadvertised object 1":                                                 "the host does not give a file by its ID. It has to take git's protocol 2, and an ssh server the variable GIT_PROTOCOL",
		"fatal: couldn't find remote ref HEAD":                                                                           "the repository has no commit at its HEAD",
		"fatal: attempting to allocate 209715300 over limit 67108864":                                                    "git needs more memory: attempting to allocate 209715300 over limit 67108864",
		"remote: Could not resolve host":                                                                                 "",
		"":                                                                                                               "",
	} {
		a := h.address(t, "top")
		if want == "" {
			want = fmt.Sprintf(failed, a)
		}
		if got := fetchFailure(a, line).Error(); got != want {
			t.Errorf("%q: %s\nwant %s", line, got, want)
		}
	}
}
