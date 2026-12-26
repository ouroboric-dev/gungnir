package layers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// tree is a tree of repositories in memory, by address. As a Source it gives their heads.
type tree struct {
	t     *testing.T
	repos map[string]map[string]string // the files of each, by path
	at    map[string]map[string]string // the files of a commit that is no head
	mu    sync.Mutex
	asked []string // each address, and @<commit> where one was wanted, in the order in which they were read
}

func (s *tree) Read(_ context.Context, a schema.Address, commit string) (Level, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if commit != "" {
		s.asked = append(s.asked, a.String()+"@"+commit)
		if texts, ok := s.at[commit]; ok {
			return levelOf(texts, commit), nil
		}
		return Level{}, fmt.Errorf("%s: it cannot be read", a)
	}
	s.asked = append(s.asked, a.String())
	for address, texts := range s.repos {
		if same(parse(s.t, address), a) {
			l := levelOf(texts, strings.Repeat("1", 40))
			if texts[lintConfig] == "" {
				l.withHook()
			}
			return l, nil
		}
	}
	return Level{}, fmt.Errorf("%s: it cannot be read", a)
}

// withHook gives a level that has none a lint config with the right hook under the parent that it names.
func (l *Level) withHook() {
	_, after, named := strings.Cut(string(l.Files[up]), "\nparent: ")
	if _, ok := l.Files[lintConfig]; ok || !named {
		return
	}
	address, _, _ := strings.Cut(after, "\n")
	args := "[]"
	if at, ok := strings.CutPrefix(address, hub[:len(hub)-len("org/")]); ok {
		args = "[--parent, " + at + "]"
	}
	l.Files[lintConfig] = []byte(hooked(args))
}

func levelOf(texts map[string]string, commit string) Level {
	l := Level{Files: Files{}, At: commit}
	for path, text := range texts {
		if text == "no file" {
			continue
		}
		if what, ok := map[string]What{"a link": Link, "another name": OtherName, "a plain file": PlainFile}[text]; ok {
			l.Odd = append(l.Odd, Odd{Path: path, What: what})
		} else {
			l.Files[path] = []byte(text)
		}
	}
	return l
}

const (
	hub = "https://github.com/org/"
	up  = schema.HierarchyFile
)

// parent is a hierarchy.yaml.
func parent(address string, children ...string) string {
	text := "version: 1\n"
	if address != "" {
		text += "parent: " + address + "\n"
	}
	if len(children) > 0 {
		text += "children:\n- " + strings.Join(children, "\n- ") + "\n"
	}
	return text
}

type texts = map[string]string

// threeLevels is top > mid > leaf, and the leaf's own files.
func threeLevels(t *testing.T) (*tree, texts) {
	return &tree{t: t, repos: map[string]map[string]string{
			hub + "top": {up: parent("", hub+"mid"), "standards/a.md": "## OU-AA-01 (MUST) x\n", "standards/" + baseline: "images: {min_age_days: 7}\n"},
			hub + "mid": {up: parent(hub+"top", hub+"leaf"), "standards/z.md": "## MM-02 (MUST) x\n\n## MM-01 (MAY) x\n", "standards/b.md": "## MM-03 (MUST) x\n"},
		}},
		texts{up: parent(hub + "mid"), "standards/c.md": "## LL-01 (MUST) x\n", "standards/" + baseline: "images: {min_age_days: 14}\n"}
}

// checkout makes the working tree of a repository with these files, none of them committed, and a remote origin or none.
func checkout(t *testing.T, origin string, own texts) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	unset(t, "GITHUB_REPOSITORY", "GITHUB_SERVER_URL", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE")
	dir := filepath.Join(t.TempDir(), "folder")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(codeOwnerFiles, func(path string) bool { _, ok := own[path]; return ok }) {
		write(t, dir, "CODEOWNERS", "* @org/team\n") // else each check of a repository with a parent warns
	}
	for path, text := range own {
		write(t, dir, path, text)
	}
	gitIn(t, filepath.Join(dir, ".git"), nil, "init", "-q", "--template=")
	if origin != "" {
		gitIn(t, filepath.Join(dir, ".git"), nil, "config", "remote.origin.url", origin)
	}
	return dir
}

func options(s *tree, dir string) Options {
	return Options{Dir: dir, Source: s, Now: noon("2026-12-25")}
}

func resolved(t *testing.T, o Options) *Result {
	t.Helper()
	r, err := Resolve(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	r.Problems = withoutPins(r.Problems)
	return r
}

// withoutPins leaves out the warnings on what the check cannot compare, since most trees of these tests have no pins. The
// tests of gone_test.go ask for them.
func withoutPins(problems []Problem) []Problem {
	return slices.DeleteFunc(problems, func(p Problem) bool {
		return p.Warning && (strings.HasSuffix(p.Message, " is not reported") || strings.HasSuffix(p.Message, " pins yet"))
	})
}

// stopped asks for an error of one line that holds each text, and no result.
func stopped(t *testing.T, o Options, want ...string) {
	t.Helper()
	r, err := Resolve(t.Context(), o)
	if err == nil || r != nil || strings.Contains(err.Error(), "\n") {
		t.Errorf("result %+v, error %v, want %q", r, err, want)
		return
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q\nwant  %q", err, w)
		}
	}
}

func names(chain []Level) string {
	var all []string
	for _, l := range chain {
		all = append(all, l.Name)
	}
	return strings.Join(all, " > ")
}

func TestChain(t *testing.T) {
	s, own := threeLevels(t)
	dir := checkout(t, hub+"leaf", own)
	r := resolved(t, options(s, dir))
	expect(t, r.Problems)
	if got := names(r.Chain); got != "top > mid > leaf" {
		t.Errorf("chain %s", got)
	}
	if want := []string{hub + "mid", hub + "top"}; !slices.Equal(s.asked, want) {
		t.Errorf("asked for %q", s.asked)
	}
	if r.Chain[0].At == "" || r.Chain[2].At != "" || r.Chain[2].Addr.String() != hub+"leaf" {
		t.Errorf("chain %+v", r.Chain)
	}
	var ids []string
	for _, rule := range r.Rules {
		ids = append(ids, rule.Level+" "+rule.ID)
	}
	if want := []string{"top OU-AA-01", "mid MM-03", "mid MM-02", "mid MM-01", "leaf LL-01"}; !slices.Equal(ids, want) {
		t.Errorf("rules %q", ids)
	}
	if v := r.Data[baseline].Map["images"].Map["min_age_days"]; v.String() != "14" || v.Layer != "leaf" {
		t.Errorf("days %s of %s", v, v.Layer)
	}
	o := options(s, dir) // with no day given, it is today's
	o.Now = time.Time{}
	write(t, dir, "standards/urd/exceptions.yaml", strings.NewReplacer("RR-13", "LL-01", "[helheim-go, odin, gleipnir]", "['*']", "2026-12-11", "2001-01-01", "2026-12-22", "2001-01-02").Replace(record))
	expect(t, resolved(t, o).Problems, "EX-2026-001: expired after 2001-01-02")
	// Each check is made, with the whole chain, and a folder below the top will do.
	write(t, dir, "standards/c.md", "## OU-AA-02 (MUST) x\n")
	write(t, dir, "standards/"+baseline, "images: {min_age_days: 1}\n")
	write(t, dir, "standards/urd/exceptions.yaml", "- 1\n")
	write(t, dir, "standards/a.yml", "")
	write(t, dir, "deep/er/x", "")
	expect(t, resolved(t, options(s, filepath.Join(dir, "deep/er"))).Problems, "leaf:standards/a.yml: the check does not read this name",
		"leaf:standards/c.md:1: prefix OU belongs to top, not leaf", "leaf:standards/"+baseline+": images.min_age_days", "#1: is not a mapping")
}

func TestChainRefuses(t *testing.T) {
	long := &tree{t: t, repos: map[string]map[string]string{}}
	for i := range 101 {
		long.repos[fmt.Sprintf("%sr%d", hub, i)] = texts{up: parent(fmt.Sprintf("%sr%d", hub, i+1), fmt.Sprintf("%sr%d", hub, i-1))}
	}
	long.repos[hub+"r0"] = texts{up: parent(hub + "r1")}
	long.repos[hub+"r99"][up] = parent("", hub+"r98")
	dir := checkout(t, hub+"r0", long.repos[hub+"r0"])
	if r := resolved(t, options(long, dir)); len(r.Chain) != 100 || len(r.Problems) != 0 {
		t.Errorf("%d levels, %v", len(r.Chain), r.Problems)
	}
	long.repos[hub+"r99"][up] = parent(hub+"r100", hub+"r98")
	stopped(t, options(long, dir), "more than 100 repositories", hub+"r0 ", hub+"r100")

	for name, c := range map[string]struct {
		repos map[string]map[string]string
		own   string
		want  string
	}{
		"two":          {map[string]map[string]string{hub + "b": {up: parent(hub + "a")}}, parent(hub + "b"), "a > b > a"},
		"itself":       {nil, parent(hub + "A.git"), "a > a"},
		"by its port":  {nil, parent("https://github.com:443/org/a"), "a > a"},
		"by ssh's":     {nil, parent("ssh://git@github.com:22/org/a"), "a > a"},
		"three":        {map[string]map[string]string{hub + "b": {up: parent(hub + "c")}, hub + "c": {up: parent(hub + "a")}}, parent(hub + "b"), "a > c > b > a"},
		"a ring above": {map[string]map[string]string{hub + "b": {up: parent(hub + "c")}, hub + "c": {up: parent(hub + "b")}}, parent(hub + "b"), ": b > c > b"},
		"one name":     {map[string]map[string]string{"https://github.com/other/a": {up: parent(hub + "a")}}, parent("https://github.com/other/a"), "github.com/org/a > github.com/other/a > github.com/org/a"},
	} {
		t.Run(name, func(t *testing.T) {
			s := &tree{t: t, repos: c.repos}
			stopped(t, options(s, checkout(t, hub+"a", texts{up: c.own})), "ring", c.want)
			if len(s.asked) != len(c.repos) {
				t.Errorf("asked for %q", s.asked)
			}
		})
	}

	s, own := threeLevels(t)
	own["standards/a.yml"] = "" // a problem, which is not said
	dir = checkout(t, hub+"leaf", own)
	broken := maps.Clone(s.repos)
	delete(s.repos, hub+"mid")
	stopped(t, options(s, dir), hub+"mid: it cannot be read")
	for text, want := range map[string]string{"version: 2\n": "", "version: 1\nchildren: [../x]\n": "", "a link": "is a symbolic link"} {
		s.repos = maps.Clone(broken)
		s.repos[hub+"mid"] = texts{up: text}
		stopped(t, options(s, dir), hub+"mid", up, want)
		if len(s.asked) == 0 || slices.Contains(s.asked, hub+"top") {
			t.Errorf("asked for %q", s.asked)
		}
	}
	s.repos[hub+"mid"] = texts{schema.GuardrailsFolder: "a link"}
	stopped(t, options(s, dir), hub+"mid", schema.GuardrailsFolder+": is a symbolic link")

	// The same for the repository that is checked, of which a link is not taken for a file that is absent.
	s.asked = nil
	write(t, dir, up, "version: 1\nparent: x\n")
	stopped(t, options(s, dir), "leaf", up, "parent")
	for _, path := range []string{up, schema.GuardrailsFolder, ".ygg"} {
		if err := os.RemoveAll(filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("nothing", filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
		stopped(t, options(s, dir), "leaf", path+": is a symbolic link")
		if err := os.Remove(filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.asked) != 0 {
		t.Errorf("asked for %q", s.asked)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Resolve(ctx, options(s, dir)); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestChainWithOneName(t *testing.T) {
	const a, b = "https://github.com/acme/standards", "https://github.com/acme-shop/standards"
	upper := texts{up: parent("", b), "standards/a.md": "## OU-AA-01 (MUST) x\n"}
	s := &tree{t: t, repos: map[string]map[string]string{a: upper}}
	dir := checkout(t, "git@github.com:acme-shop/standards.git", texts{up: parent(a), "standards/b.md": "## OU-BB-01 (MUST) x\n"})
	r := resolved(t, options(s, dir))
	expect(t, r.Problems, "github.com/acme-shop/standards:standards/b.md:1: prefix OU belongs to github.com/acme/standards, not github.com/acme-shop/standards")
	// A scope goes by the name still.
	upper["standards/"+exceptions] = strings.NewReplacer("RR-13", "OU-AA-01", "[helheim-go, odin, gleipnir]", "[standards]").Replace(record)
	write(t, dir, "standards/b.md", "")
	r = resolved(t, options(s, dir))
	if len(r.Problems) != 1 || !r.Problems[0].Warning || !strings.HasPrefix(r.Problems[0].String(), "github.com/acme/standards:standards/urd/exceptions.yaml: warning: EX-2026-001: expired") {
		t.Errorf("problems %v", r.Problems)
	}
}

func submodule(name, path, url string) string {
	return "[submodule \"" + name + "\"]\n\tpath = " + path + "\n\turl = " + url + "\n"
}

func TestAChildIsListed(t *testing.T) {
	const leaf = hub + "leaf"
	for name, c := range map[string]struct {
		origin, children, modules string
		line                      string // to add; "" when it is listed
	}{
		"a submodule":             {leaf, "", submodule("x", "products/leaf", "git@github.com:org/leaf.git"), ""},
		"a relative submodule":    {leaf, "", submodule("x", "products/leaf", "../leaf.git"), ""},
		"under children":          {leaf, leaf, "", ""},
		"with https's port":       {leaf, "https://github.com:443/org/leaf", "", ""},
		"with ssh's port":         {leaf, "", submodule("x", "y", "ssh://git@github.com:22/org/leaf"), ""},
		"with another's port":     {leaf, "https://github.com:22/org/leaf", "", "- https://github.com/org/leaf.git"},
		"origin with ssh's port":  {"ssh://git@git.example:22/a/leaf", "", "", "- https://git.example/a/leaf.git"},
		"both":                    {leaf, leaf + ".git", submodule("x", "leaf", leaf), ""},
		"only in standards":       {leaf, "", submodule("x", "standards/x", leaf), "- https://github.com/org/leaf.git"},
		"in standards, dressed":   {leaf, "", submodule("x", "./standards//x", leaf), "- https://github.com/org/leaf.git"},
		"not listed":              {leaf, hub + "other", submodule("x", "y", hub+"another"), "- https://github.com/org/leaf.git"},
		"nothing":                 {leaf + ".git/", "", "", "- https://github.com/org/leaf.git"},
		"origin over ssh":         {"git@github.com:org/leaf", "", "", "- https://github.com/org/leaf.git"},
		"origin with a user":      {"ssh://me@git.example/a%20b/leaf.git", "", "", "- https://git.example/a%20b/leaf.git"},
		"origin with a % in scp":  {"git@git.example:/a%b/leaf", "", "", "- https://git.example/a%25b/leaf.git"},
		"origin with an ssh port": {"ssh://git@git.example:2222/a/leaf", "", "", "- ssh://git@git.example:2222/a/leaf.git"},
		"origin with a port":      {"https://git.example:8443/a/leaf", "", "", "- https://git.example:8443/a/leaf.git"},
	} {
		t.Run(name, func(t *testing.T) {
			var children []string
			if c.children != "" {
				children = []string{c.children}
			}
			s := &tree{t: t, repos: map[string]map[string]string{hub + "mid": {up: parent("", children...), gitmodules: c.modules}}}
			r := resolved(t, options(s, checkout(t, c.origin, texts{up: parent(hub + "mid")})))
			if c.line == "" {
				expect(t, r.Problems)
				return
			}
			expect(t, r.Problems, "leaf:"+up+": names mid as its parent, and mid does not list leaf")
			if text := r.Problems[0].Message; !strings.Contains(text, `"`+c.line+`"`) || !strings.Contains(text, "submodule") {
				t.Errorf("message %q", text)
			}
			if a := parse(t, strings.TrimPrefix(c.line, "- ")); !same(a, r.Chain[1].Addr) {
				t.Errorf("the line names %s, not %s", a, r.Chain[1].Addr)
			}
		})
	}
}

func TestParentFlag(t *testing.T) {
	for name, c := range map[string]struct{ hierarchy, want string }{
		"right":           {parent(hub + "Mid.git"), ""},
		"over ssh":        {parent("ssh://git@github.com/org/mid"), ""},
		"no file":         {"", "none"},
		"no parent":       {parent(""), "none"},
		"another":         {parent(hub + "top"), hub + "top"},
		"on another host": {parent("https://git.example/org/mid"), "https://git.example/org/mid"},
	} {
		t.Run(name, func(t *testing.T) {
			own := texts{}
			if c.hierarchy != "" {
				own[up] = c.hierarchy
			}
			listed := texts{up: parent("", hub+"leaf")}
			s := &tree{t: t, repos: map[string]map[string]string{hub + "mid": listed, hub + "top": listed, "https://git.example/org/mid": listed}}
			o := options(s, checkout(t, hub+"leaf", own))
			o.Parent = new("org/mid")
			r := resolved(t, o)
			if c.want == "" {
				expect(t, r.Problems)
				return
			}
			expect(t, r.Problems, "leaf:"+up+": the parent is "+c.want+", and --parent wants https://github.com/org/mid")
			if wanted := 1 + strings.Count(c.hierarchy, "parent:"); len(r.Chain) != wanted { // it goes on with the chain of the file
				t.Errorf("chain %s", names(r.Chain))
			}
		})
	}
	s, own := threeLevels(t)
	dir := checkout(t, hub+"leaf", own)
	for _, bad := range []string{"", "org", "org/mid/x", "https://github.com/org/mid", "org/", "/mid", "org/..", "org/a b", "github.com:org/mid", "org/mid\n", "org/m?d"} {
		for flag, o := range map[string]Options{"--parent": {Parent: &bad}, "--repo": {Repo: &bad}} {
			o.Dir, o.Source = dir, s
			stopped(t, o, flag, "<owner>/<repository>")
			o.Dir = "/none/such" // the flag is looked at first
			stopped(t, o, flag)
		}
	}
	stopped(t, Options{Dir: dir, Source: s, Repo: new(""), Flags: Flags{Repo: "--as"}}, "--as: not of the form")
	stopped(t, Options{Dir: dir, Source: s, Parent: new(""), Flags: Flags{Parent: "--above"}}, "--above: not of the form")
	if len(s.asked) != 0 {
		t.Errorf("asked for %q", s.asked)
	}
	o := options(s, dir)
	o.Parent, o.Flags = new("org/top"), Flags{Parent: "--above"}
	expect(t, resolved(t, o).Problems, "the parent is "+hub+"mid, and --above wants "+hub+"top")
	s.asked = nil
	stopped(t, Options{Dir: checkout(t, "", own), Source: s, Flags: Flags{Parent: "--above"}}, "is not known: set GITHUB_REPOSITORY or the remote origin")
}

func TestIdentity(t *testing.T) {
	const line = "names mid as its parent, and mid does not list "
	for name, c := range map[string]struct{ flag, variable, server, origin, want string }{
		"the flag":        {"o/flag", "o/variable", "https://git.example", hub + "origin", "https://github.com/o/flag"},
		"the variable":    {"", "o/variable", "", "", "https://github.com/o/variable"},
		"a bad origin":    {"", "o/variable", "", "/srv/x", "https://github.com/o/variable"},
		"with its server": {"", "o/variable", "https://git.example/", "", "https://git.example/o/variable"},
		"one name twice":  {"", "O/variable", "", "ssh://git@github.com:22/o/Variable.git", "https://github.com/o/variable"},
		"a password":      {"", "", "", "https://me:word@github.com/org/origin.git", hub + "origin"},
		"a token":         {"", "", "", "https://word@github.com:443/org/origin", hub + "origin"},
		"with an @":       {"", "", "", "https://me:word@x@github.com/org/origin", hub + "origin"},
		"over ssh":        {"", "", "", "ssh://me:word@git.example:2222/org/origin", "https://git.example:2222/org/origin"},
		"a server alone":  {"", "", "https://git.example", hub + "origin", hub + "origin"},
		"origin":          {"", "", "", "git@github.com:org/origin.git", hub + "origin"},
	} {
		t.Run(name, func(t *testing.T) {
			s := &tree{t: t, repos: map[string]map[string]string{hub + "mid": {}}}
			o := options(s, checkout(t, c.origin, texts{up: parent(hub + "mid")}))
			if c.flag != "" {
				o.Repo = &c.flag
			}
			t.Setenv("GITHUB_REPOSITORY", c.variable)
			t.Setenv("GITHUB_SERVER_URL", c.server)
			r := resolved(t, o)
			a := parse(t, c.want)
			expect(t, r.Problems, line+r.Chain[1].Name)
			if text := fmt.Sprint(r.Problems, r.Chain[1].Addr); strings.Contains(text, "word") {
				t.Error(text)
			}
			if !same(r.Chain[1].Addr, a) || !strings.EqualFold(r.Chain[1].Name, a.Name()) {
				t.Errorf("%s at %s", r.Chain[1].Name, r.Chain[1].Addr)
			}
		})
	}
	s, own := threeLevels(t)
	for origin, want := range map[string]string{"": "the address of this repository is not known", "http://me:word@github.com/org/leaf": "the address of the remote origin", "/srv/leaf": "the address of the remote origin"} {
		o := options(s, checkout(t, origin, own))
		stopped(t, o, want, "GITHUB_REPOSITORY", "--repo", "origin")
		if _, err := Resolve(t.Context(), o); strings.Contains(err.Error(), "word") {
			t.Errorf("error %v", err)
		}
	}
	dir := checkout(t, hub+"leaf", own)
	gitIn(t, filepath.Join(dir, ".git"), nil, "config", "--add", "remote.origin.url", hub+"other")
	stopped(t, options(s, dir), "the remote origin has more than one address: give --repo <owner>/<repository>")

	// Two that are known and differ leave the address unknown, since each may be the wrong one.
	for origin, server := range map[string]string{hub + "other": "", "https://me:word@github.com/org/other": "", "https://git.example/org/leaf": "", hub + "leaf": "https://git.example"} {
		conflict := func(files texts) Options {
			o := options(s, checkout(t, origin, files))
			t.Setenv("GITHUB_REPOSITORY", "org/leaf")
			t.Setenv("GITHUB_SERVER_URL", server)
			return o
		}
		const want = "run the command without GITHUB_REPOSITORY, or set the remote: git remote set-url origin <address>"
		o := conflict(own)
		stopped(t, o, "GITHUB_REPOSITORY names ", "/org/leaf and the remote origin https://", ": give --repo <owner>/<repository>, or "+want)
		o.Flags = Flags{Parent: "--above"} // a program that has no such option names none
		stopped(t, o, ": "+want)
		if _, err := Resolve(t.Context(), o); err != nil && (strings.Contains(err.Error(), "word") || strings.Contains(err.Error(), "--repo")) {
			t.Error(err)
		}
		o = conflict(nil) // with no parent none is needed
		if r := resolved(t, o); len(r.Problems) != 0 || r.Chain[0].Name != "folder" || r.Chain[0].Addr != (schema.Address{}) {
			t.Errorf("chain %+v, problems %v", r.Chain, r.Problems)
		}
		o.Parent = new("org/mid")
		expect(t, resolved(t, o).Problems, "the parent is none, and --parent wants")
	}
	o := options(s, checkout(t, hub+"leaf", own))
	for variable, server := range map[string]string{"leaf": "", "org/leaf": "http://git.example", "org/leaf/x": ""} {
		t.Setenv("GITHUB_REPOSITORY", variable)
		t.Setenv("GITHUB_SERVER_URL", server)
		stopped(t, o, "GITHUB_REPOSITORY")
	}
	if len(s.asked) != 0 {
		t.Errorf("asked for %q", s.asked)
	}

	// With no parent none is asked for, and a wrong one does no harm. The name is that of the folder then.
	for _, origin := range []string{"", "/srv/leaf", hub + "leaf"} {
		dir := checkout(t, origin, texts{gitmodules: submodule("x", "y", "../y.git")})
		t.Setenv("GITHUB_REPOSITORY", "x")
		r := resolved(t, options(s, dir))
		expect(t, r.Problems)
		if len(r.Chain) != 1 || r.Chain[0].Name != "folder" || r.Chain[0].Addr != (schema.Address{}) {
			t.Errorf("chain %+v", r.Chain)
		}
	}
	if r := resolved(t, options(s, checkout(t, hub+"alone", nil))); r.Chain[0].Name != "alone" {
		t.Errorf("name %s", r.Chain[0].Name)
	}
}

func TestTheWorkingTree(t *testing.T) {
	s, own := threeLevels(t)
	dir := checkout(t, hub+"leaf", own)
	gitDir := filepath.Join(dir, ".git")
	gitIn(t, gitDir, nil, "--work-tree="+dir, "add", "-A", dir)
	gitIn(t, gitDir, nil, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x")
	expect(t, resolved(t, options(s, dir)).Problems)
	write(t, dir, "standards/new.md", "## OU-AA-01 (MUST) x\n")
	expect(t, resolved(t, options(s, dir)).Problems, "leaf:standards/new.md:1: duplicate rule ID OU-AA-01")

	// A worktree and a repository inside another one are each the top of their own.
	linked := filepath.Join(t.TempDir(), "linked")
	gitIn(t, gitDir, nil, "worktree", "add", "-q", linked)
	expect(t, resolved(t, options(s, linked)).Problems)
	inner := filepath.Join(dir, "inner")
	write(t, inner, "x/y", "")
	gitIn(t, filepath.Join(inner, ".git"), nil, "init", "-q", "--template=")
	if r := resolved(t, options(s, filepath.Join(inner, "x"))); len(r.Chain) != 1 || r.Chain[0].Name != "inner" {
		t.Errorf("chain %s", names(r.Chain))
	}
	// A .git that is none may be a repository that broke, so the one around it is not taken for it.
	write(t, dir, "sub/.git/x", "")
	write(t, dir, "sub/deep/x", "")
	const broken = "sub/.git: is broken, or its working tree is another folder"
	stopped(t, options(s, filepath.Join(dir, "sub")), broken)
	stopped(t, options(s, filepath.Join(dir, "sub/deep")), broken)

	// A submodule whose repository is gone, and a working tree that is said to be elsewhere, are not the one around them.
	write(t, dir, "gone/.git", "gitdir: ../none\n")
	stopped(t, options(s, filepath.Join(dir, "gone")), "gone: is in no git repository that can be read")
	write(t, dir, "moved/x", "")
	gitIn(t, filepath.Join(dir, "moved/.git"), nil, "init", "-q", "--template=")
	gitIn(t, filepath.Join(dir, "moved/.git"), nil, "config", "core.worktree", t.TempDir())
	stopped(t, options(s, filepath.Join(dir, "moved")), "moved/.git: is broken, or its working tree is another folder")
	gitIn(t, filepath.Join(dir, "moved/.git"), nil, "config", "core.worktree", dir)
	stopped(t, options(s, filepath.Join(dir, "moved")), "moved/.git: is broken, or its working tree is another folder")

	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	expect(t, resolved(t, options(s, filepath.Join(dir, "standards"))).Problems, "duplicate rule ID")
	unset(t, "GIT_TEST_ASSUME_DIFFERENT_OWNER")

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(dir, "standards"), link); err != nil {
		t.Fatal(err)
	}
	expect(t, resolved(t, options(s, link)).Problems, "duplicate rule ID")

	t.Chdir(filepath.Join(dir, "standards"))
	expect(t, resolved(t, options(s, "")).Problems, "duplicate rule ID")

	none := t.TempDir()
	write(t, none, up, parent(""))
	stopped(t, options(s, none), none+": is in no git repository")
	stopped(t, options(s, filepath.Join(none, "gone")), filepath.Join(none, "gone")+": ", "no such file or directory")
	stopped(t, options(s, filepath.Join(none, up)), up+": is not a folder")
	bare := filepath.Join(t.TempDir(), ".git")
	gitIn(t, bare, nil, "init", "-q", "--bare", "--template=")
	stopped(t, options(s, filepath.Dir(bare)), "is in no git repository")
}

func TestRefusedBeforeARead(t *testing.T) {
	s := &tree{t: t}
	dir := checkout(t, hub+"leaf", nil)
	for _, bad := range []string{"ext::sh -c id", "file:///srv/x", "../x", "-u", "http://github.com/a/b", "git@github.com:a/b", "https://me:word@github.com/a/b",
		"https://github.com/a%2F..%2Fb", "https://git.example./a", "https://-x/a", "https://github.com/", "\"https://github.com/a b\"", "\"\""} {
		write(t, dir, up, "version: 1\nparent: "+bad+"\n")
		stopped(t, options(s, dir), "leaf", up, "parent")
		if _, err := Resolve(t.Context(), options(s, dir)); strings.Contains(err.Error(), "word") {
			t.Errorf("error %v", err)
		}
	}
	if len(s.asked) != 0 {
		t.Errorf("asked for %q", s.asked)
	}
}

func TestABadGitmodules(t *testing.T) {
	good := submodule("good", "products/leaf", hub+"leaf")
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"does not parse":     {good + "[submodule \"x\n", []string{"does not parse: bad config line 4"}},
		"no address":         {good + "[submodule \"x\"]\n\tpath = y\n", []string{`submodule "x": has no address`}},
		"an empty address":   {good + submodule("x", "y", ""), []string{`submodule "x": has no address`}},
		"a key with nothing": {good + "[submodule \"x\"]\n\tpath = y\n\turl\n", []string{`submodule "x": has no address`}},
		"no path":            {good + "[submodule \"x\"]\n\turl = " + hub + "x\n", []string{`submodule "x": has no path`}},
		"a program":          {good + submodule("x", "y", "ext::x"), []string{`submodule "x": not an address`}},
		"in standards":       {good + submodule("x", "standards/x", "ext::x"), []string{`submodule "x": not an address`}},
		"a password":         {good + submodule("x", "y", "https://me:word@github.com/a/b"), []string{`submodule "x": the address holds a credential`}},
		"neither, and more":  {good + "[submodule \"x.y\"]\n\tbranch = z\n" + submodule("a\u202e", "b", "/srv/x"), []string{`submodule "a\u202e": not an address`, `submodule "x.y": has no path`, `submodule "x.y": has no address`}},
		"two addresses":      {good + submodule("x", "y", hub+"x") + submodule("x", "z", hub+"y"), []string{`submodule "x": has two values for path`, `submodule "x": has two values for url`}},
		"above":              {good + submodule("x", "../y", hub+"x"), []string{`submodule "x": git does not take its path`}},
		"above, inside":      {good + submodule("x", "a/../y", hub+"x"), []string{`submodule "x": git does not take its path`}},
		"absolute":           {good + submodule("x", "/y", hub+"x"), []string{`submodule "x": git does not take its path`}},
		"the top":            {good + submodule("x", "./", hub+"x"), []string{`submodule "x": git does not take its path`}},
		"an option":          {good + submodule("x", "-y", hub+"x"), []string{`submodule "x": git does not take its path`}},
		"dots":               {good + submodule("x", "y/..z", hub+"x"), nil},
		"a name above":       {good + submodule("../x", "y", hub+"x"), []string{`submodule "../x": git does not take its name`}},
		"a name with ..":     {good + submodule(`x\\..\\y`, "y", hub+"x"), []string{`submodule "x\..\y": git does not take its name`}},
		"an absolute name":   {good + submodule("/x", "y", hub+"x"), nil},
		"a name with dots":   {good + submodule("..x", "y", hub+"x"), nil},
		"one path twice":     {good + submodule("x", "./products/leaf/", hub+"x"), []string{`submodule "x": has the path of submodule "good"`}},
		"a long name":        {good + submodule(strings.Repeat("é", 101), "y", "ext::x"), []string{`submodule "` + strings.Repeat("é", 100) + `…": not an address`}},
		"a name of 100":      {good + submodule(strings.Repeat("é", 100), "y", "ext::x"), []string{`submodule "` + strings.Repeat("é", 100) + `": not an address`}},
		"no name":            {good + "[submodule]\n\tpath = y\n", []string{`holds a submodule with no name`}},
		"other settings":     {good + "[core]\n\tfsmonitor = false\n[include]\n\tpath = /none\n", nil},
		"names in capitals":  {strings.Replace(good, "submodule", "SubModule", 1), nil},
	} {
		t.Run(name, func(t *testing.T) {
			s := &tree{t: t, repos: map[string]map[string]string{hub + "mid": {gitmodules: c.text}}}
			dir := checkout(t, hub+"leaf", texts{up: parent(hub + "mid")})
			var want []string
			for _, w := range c.want {
				want = append(want, "mid:.gitmodules: "+w)
			}
			if name == "does not parse" { // so that it lists nothing
				want = append([]string{"mid does not list leaf"}, want...)
			}
			r := resolved(t, options(s, dir))
			expect(t, r.Problems, want...)
			if text := fmt.Sprint(r.Problems); strings.Contains(text, "word@") {
				t.Error(text)
			}
			// The same in the repository that is checked.
			dir = checkout(t, hub+"mid", texts{gitmodules: c.text})
			expect(t, resolved(t, options(s, dir)).Problems, want[len(want)-len(c.want):]...)
		})
	}
}

func TestChainWithAScopeThatCannotBeChecked(t *testing.T) {
	s, own := threeLevels(t)
	mid := s.repos[hub+"mid"]
	scoped := func(names string) string {
		return strings.NewReplacer("RR-13", "MM-01", "[helheim-go, odin, gleipnir]", names, "2026-12-22", "2026-12-31").Replace(record)
	}
	dir := checkout(t, hub+"leaf", own)
	mid["standards/"+exceptions] = scoped("[leaf]")
	expect(t, resolved(t, options(s, dir)).Problems)
	mid["standards/"+exceptions] = scoped("[leaf, zz]")
	expect(t, resolved(t, options(s, dir)).Problems, "mid:standards/urd/exceptions.yaml: EX-2026-001: scope zz is not a repo below mid")

	// What a layer does not list is not below it, though the chain goes on.
	top := s.repos[hub+"top"]
	delete(mid, "standards/"+exceptions)
	top["standards/"+exceptions] = strings.Replace(scoped("[leaf]"), "MM-01", "OU-AA-01", 1)
	expect(t, resolved(t, options(s, dir)).Problems)
	top[up] = parent("")
	expect(t, resolved(t, options(s, dir)).Problems, "scope leaf is not a repo below top")
	top[up] = parent("", hub+"mid")
	delete(top, "standards/"+exceptions)

	mid[up] = parent(hub+"top", hub+"leaf", hub+"side")
	mid[gitmodules] = submodule("x", "y", "../side.git")
	mid["standards/"+exceptions] = scoped("[leaf, side, zz]")
	const want = "mid: EX-2026-001: cannot check the scope: zz was not found, and these repositories below mid could not be read: https://github.com/org/side.git: it cannot be read"
	r, err := Resolve(t.Context(), options(s, dir))
	if err == nil || err.Error() != want || r == nil || len(r.Problems) != 0 || names(r.Chain) != "top > mid > leaf" {
		t.Errorf("result %+v, error %v", r, err)
	}
	write(t, dir, "standards/a.yml", "")
	r, err = Resolve(t.Context(), options(s, dir))
	if err == nil || err.Error() != want || r == nil {
		t.Fatalf("result %+v, error %v", r, err)
	}
	expect(t, r.Problems, "leaf:standards/a.yml")
}

// A .gitmodules is read apart from any repository, and a git that fails for another reason makes no problem of the file.
func TestGitmodulesAreReadApart(t *testing.T) {
	s, own := threeLevels(t)
	s.repos[hub+"mid"][gitmodules] = submodule("x", "y", hub+"z")
	dir := checkout(t, hub+"leaf", own)
	elsewhere := t.TempDir()
	gitIn(t, filepath.Join(elsewhere, ".git"), nil, "init", "-q", "--bare", "--template=")
	write(t, elsewhere, ".git/config", "[bad\n")
	t.Chdir(elsewhere)
	expect(t, resolved(t, options(s, dir)).Problems)

	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	program(t, filepath.Join(bin, "git"), "case \"$*\" in *--file*) echo 'fatal: no memory' >&2; exit 128;; esac\nexec '"+git+"' \"$@\"\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	stopped(t, options(s, dir), "git config: no memory")
}

// A submodule that is not checked out is a folder of the repository around it, which must not be checked in its place.
func TestASubmoduleThatIsNotCheckedOut(t *testing.T) {
	s, own := threeLevels(t)
	dir := checkout(t, hub+"leaf", own)
	gitDir := filepath.Join(dir, ".git")
	const odd = "*products/*[a]\\é"
	for _, path := range []string{"products/leaf", odd} {
		gitIn(t, gitDir, nil, "update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("1", 40)+","+path)
		write(t, dir, path+"/in/it/x", "")
	}
	write(t, dir, "products/leaf2/x", "")
	write(t, dir, "products/ba\\é/x", "")
	write(t, dir, "products/*[a]\\é/x", "")
	for folder, path := range map[string]string{"products/leaf": "products/leaf", "products/leaf/in/it": "products/leaf", odd: odd, odd + "/in": odd} {
		stopped(t, options(s, filepath.Join(dir, folder)), filepath.Join(dir, folder)+": is not checked out: it is in the submodule ", onOneLine(path))
	}
	for _, folder := range []string{"", "products", "products/leaf2", "products/ba\\é", "products/*[a]\\é"} {
		expect(t, resolved(t, options(s, filepath.Join(dir, folder))).Problems)
	}
	gitIn(t, gitDir, strings.NewReader(""), "update-index", "--add", "--cacheinfo", "100644,"+strings.Repeat("1", 40)+",products/leaf2") // a file once
	expect(t, resolved(t, options(s, filepath.Join(dir, "products/leaf2"))).Problems)
	if err := os.RemoveAll(filepath.Join(dir, "products/leaf/in")); err != nil { // as git leaves it
		t.Fatal(err)
	}
	stopped(t, options(s, filepath.Join(dir, "products/leaf")), "is not checked out")
	gitIn(t, filepath.Join(dir, "products/leaf/.git"), nil, "init", "-q", "--template=")
	if r := resolved(t, options(s, filepath.Join(dir, "products/leaf"))); len(r.Chain) != 1 {
		t.Errorf("chain %s", names(r.Chain))
	}
}

func TestAHierarchyFileThatIsOnlyInTheIndex(t *testing.T) {
	s, own := threeLevels(t)
	dir := checkout(t, hub+"leaf", own)
	gitDir := filepath.Join(dir, ".git")
	in := func(args ...string) {
		t.Helper()
		gitIn(t, gitDir, nil, append([]string{"--work-tree=" + dir}, args...)...)
	}
	in("add", "-A", dir)
	const want = "leaf: " + up + ": is in the index and not in the working tree"
	write(t, dir, schema.GuardrailsFolder+"/x", "") // else the folder is empty, which stops the check by itself
	for _, gone := range []string{up, ".ygg"} {
		if err := os.RemoveAll(filepath.Join(dir, gone)); err != nil {
			t.Fatal(err)
		}
		stopped(t, options(s, dir), want)
	}
	in("update-index", "--skip-worktree", up)
	stopped(t, options(s, dir), want)
	in("update-index", "--no-skip-worktree", up)
	in("update-index", "--force-remove", up) // the commit removes it
	if r := resolved(t, options(s, dir)); len(r.Chain) != 1 {
		t.Errorf("chain %s", names(r.Chain))
	}
	in("update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("1", 40)+",.ygg")
	stopped(t, options(s, dir), "leaf: .ygg: is in the index and not in the working tree")
	if len(s.asked) != 0 {
		t.Errorf("asked for %q", s.asked)
	}
}

// Without this a sparse checkout passes with fewer rules than the repository has.
func TestAFileThatIsOnlyInTheIndex(t *testing.T) {
	const end = ": is in the index and not in the working tree: bring it back, or stage its removal"
	s, own := threeLevels(t)
	own["standards/urd/"+baseline] = "a: 1\n"
	own["standards/"+exceptions] = "[]\n"
	own["standards/deep/er/d.md"] = ""
	own["standards/logo.svg"], own[".ygg/other.yaml"], own[schema.GuardrailsFolder+"/other.yaml"] = "x", "x", "x"
	own[gitmodules], own[lintConfig] = submodule("x", "y", hub+"x"), "repos: []\n"
	s.repos[hub+"top"]["standards/hvergelmir/pins.yaml"] = "a: 1\n"
	start := func(t *testing.T) (string, func(...string)) {
		dir := checkout(t, hub+"leaf", own)
		in := func(args ...string) {
			t.Helper()
			gitIn(t, filepath.Join(dir, ".git"), nil, append([]string{"--work-tree=" + dir}, args...)...)
		}
		in("add", "-A", dir)
		expect(t, resolved(t, options(s, dir)).Problems)
		return dir, in
	}
	remove := func(t *testing.T, dir, path string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"standards/c.md", "standards/" + baseline, "standards/urd/" + baseline, "standards/" + exceptions, "standards/deep/er/d.md", gitmodules, lintConfig, up} {
		t.Run(path, func(t *testing.T) {
			dir, in := start(t)
			remove(t, dir, path)
			s.asked = nil
			stopped(t, options(s, dir), "leaf: "+path+end)
			in("update-index", "--skip-worktree", path)
			stopped(t, options(s, dir), "leaf: "+path+end)
			if len(s.asked) != 0 {
				t.Errorf("asked for %q", s.asked)
			}
			in("update-index", "--no-skip-worktree", path)
			in("update-index", "--force-remove", path)
			_ = os.Remove(filepath.Dir(filepath.Join(dir, path))) // as git does with a folder that is empty then
			expect(t, resolved(t, options(s, dir)).Problems)
		})
	}
	t.Run("a sparse checkout", func(t *testing.T) {
		dir, in := start(t)
		in("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x")
		write(t, dir, ".git/info/sparse-checkout", "/*\n!/standards/\n")
		in("-c", "core.sparseCheckout=true", "read-tree", "-mu", "HEAD")
		if _, err := os.Lstat(filepath.Join(dir, standards)); err == nil {
			t.Fatal("git left standards/ there")
		}
		stopped(t, options(s, dir), "leaf: standards/", end+" (and 4 more)")
	})
	t.Run("a conflict", func(t *testing.T) {
		dir, _ := start(t)
		remove(t, dir, "standards/c.md")
		id := strings.Repeat("1", 40)
		gitIn(t, filepath.Join(dir, ".git"), strings.NewReader("0 "+id+"\tstandards/c.md\n100644 "+id+" 1\tstandards/c.md\n100644 "+id+" 2\tstandards/c.md\n"), "update-index", "--index-info")
		if _, err := Resolve(t.Context(), options(s, dir)); err == nil || err.Error() != "leaf: standards/c.md"+end {
			t.Error(err)
		}
	})
	t.Run("a folder of another repository", func(t *testing.T) {
		dir, _ := start(t)
		write(t, dir, "standards/deep/.git", "gitdir: x\n")
		stopped(t, options(s, dir), "leaf: standards/deep/er/d.md"+end)
		dir, _ = start(t)
		remove(t, dir, "standards/c.md")
		write(t, dir, "standards/c.md/.git", "gitdir: x\n")
		stopped(t, options(s, dir), "leaf: standards/c.md"+end)
	})
	t.Run("another thing in its place", func(t *testing.T) {
		dir, _ := start(t)
		remove(t, dir, "standards/deep")
		write(t, dir, "standards/deep", "x")
		stopped(t, options(s, dir), "leaf: standards/deep/er/d.md"+end)
		remove(t, dir, "standards/deep")
		if err := os.Symlink("urd", filepath.Join(dir, "standards/deep")); err != nil {
			t.Fatal(err)
		}
		expect(t, resolved(t, options(s, dir)).Problems, "leaf:standards/deep: is a symbolic link") // a problem already, which says more

		dir, _ = start(t)
		remove(t, dir, "standards/c.md")
		if err := os.Mkdir(filepath.Join(dir, "standards/c.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		stopped(t, options(s, dir), "leaf: standards/c.md"+end)
		write(t, dir, "standards/c.md/x", "")
		stopped(t, options(s, dir), "leaf: standards/c.md"+end)
	})
	t.Run("a folder that cannot be read", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root may open every folder")
		}
		dir, _ := start(t)
		closed := filepath.Join(dir, "standards/deep")
		if err := os.Chmod(closed, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(closed, 0o755)
		expect(t, resolved(t, options(s, dir)).Problems, "leaf:standards/deep: cannot be read: permission denied")
	})
	t.Run("what the check does not read", func(t *testing.T) {
		dir, in := start(t)
		for _, path := range []string{"standards/logo.svg", ".ygg/other.yaml", schema.GuardrailsFolder + "/other.yaml"} {
			remove(t, dir, path)
		}
		in("update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("1", 40)+",standards/sub")
		in("update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("1", 40)+",standards/sub.yml")
		in("update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("1", 40)+",standards/sub.md")
		expect(t, resolved(t, options(s, dir)).Problems)
	})
	// These are a problem when they are there, so they must not go unseen when they are not.
	for path, mode := range map[string]string{"standards/x.yml": "100644", "standards/link": linkMode, "standards/link.md": linkMode, ".ygg/hierarchy.yaml": "100644",
		"Standards/a.md": "100644", "STANDARDS": submoduleMode, ".YGG/x": "100644", ".GitModules": "100644", ".pre-commit-config.yml": "100644", ".Pre-Commit-Config.YML/x": "100644",
		".ygg/Hierarchy.yml/x": "100644", "standards/hvergelmir": submoduleMode, "standards/hvergelmir/pins.yaml/x": "100644"} {
		t.Run(path, func(t *testing.T) {
			dir, in := start(t)
			if strings.HasPrefix(path, "standards/hvergelmir") { // where the top has a file, and this one none
				in("update-index", "--force-remove", "standards/"+baseline)
				remove(t, dir, "standards/hvergelmir")
			}
			in("update-index", "--add", "--cacheinfo", mode+","+strings.Repeat("1", 40)+","+path)
			stopped(t, options(s, dir), "leaf: "+path+end)
		})
	}
	t.Run("a problem that is there", func(t *testing.T) {
		dir, in := start(t)
		in("update-index", "--force-remove", "standards/"+baseline)
		remove(t, dir, "standards/"+baseline) // the folder stays, as git leaves it for a submodule
		in("update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("1", 40)+",standards/hvergelmir")
		write(t, dir, "Standards/a.md", "")
		in("update-index", "--add", "--cacheinfo", "100644,"+strings.Repeat("1", 40)+",Standards/hvergelmir/pins.yaml")
		expect(t, resolved(t, options(s, dir)).Problems, "leaf:standards/hvergelmir: is an empty folder", "leaf:Standards: the check does not read this name")

		dir, in = start(t)
		in("update-index", "--force-remove", lintConfig)
		remove(t, dir, lintConfig)
		write(t, dir, lintConfig+"/y", "")
		in("update-index", "--add", "--cacheinfo", "100644,"+strings.Repeat("1", 40)+","+lintConfig+"/x")
		expect(t, resolved(t, options(s, dir)).Problems, "leaf:"+lintConfig+": is a folder, where the check expects a file")

		dir, _ = start(t)
		s.repos[hub+"top"]["standards/Hvergelmir/baseline.yaml"] = "a: 1\n"
		defer delete(s.repos[hub+"top"], "standards/Hvergelmir/baseline.yaml")
		if r := resolved(t, options(s, dir)); len(r.Problems) == 0 || r.Problems[0].Level != "top" {
			t.Errorf("problems %v", r.Problems)
		}
	})
}

// A hook has the index of a commit in GIT_INDEX_FILE. That of another repository says nothing of this one.
func TestTheIndexOfAHook(t *testing.T) {
	s, own := threeLevels(t)
	dir := checkout(t, hub+"leaf", own)
	gitDir := filepath.Join(dir, ".git")
	in := func(args ...string) {
		t.Helper()
		gitIn(t, gitDir, nil, append([]string{"--work-tree=" + dir}, args...)...)
	}
	in("add", "-A", dir)
	in("update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("1", 40)+",products/leaf")
	write(t, dir, "products/leaf/x", "")
	if err := os.Remove(filepath.Join(dir, "standards/c.md")); err != nil {
		t.Fatal(err)
	}
	const gone = "leaf: standards/c.md: is in the index and not"
	other := filepath.Join(t.TempDir(), "other")
	write(t, other, "standards/theirs.md", "")
	gitIn(t, filepath.Join(other, ".git"), nil, "init", "-q", "--template=")
	theirs := filepath.Join(other, ".git/index")
	for _, file := range []string{theirs, filepath.Join(other, "none")} { // git takes a file that is absent for an empty index
		t.Setenv("GIT_INDEX_FILE", file)
		stopped(t, options(s, dir), gone)
		stopped(t, options(s, filepath.Join(dir, "products/leaf")), "is not checked out")
	}
	unset(t, "GIT_INDEX_FILE")
	gitIn(t, filepath.Join(other, ".git"), nil, "--work-tree="+other, "add", "-A", other)
	t.Setenv("GIT_INDEX_FILE", theirs)
	stopped(t, options(s, dir), "leaf: standards/theirs.md: is in the index that GIT_INDEX_FILE names and not in the working tree: bring it back, stage its removal, or unset GIT_INDEX_FILE")

	// The hook of "git commit -a" has a removal in an index beside the repository's own, which still holds the file.
	unset(t, "GIT_INDEX_FILE")
	data, err := os.ReadFile(filepath.Join(gitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, gitDir, "next", string(data))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(gitDir, "next"))
	in("update-index", "--force-remove", "standards/c.md")
	expect(t, resolved(t, options(s, dir)).Problems)
	t.Setenv("GIT_INDEX_FILE", ".git/next") // from the top of the working tree, as git reads it
	expect(t, resolved(t, options(s, filepath.Join(dir, "standards"))).Problems)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(gitDir, "none")) // which says nothing
	stopped(t, options(s, dir), gone)
	write(t, dir, "standards/c.md", "")
	in("add", "standards/c.md")
	if err := os.Remove(filepath.Join(dir, "standards/c.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(t.Context(), options(s, dir)); err == nil || !strings.HasSuffix(err.Error(), "names and not in the working tree: bring it back, or stage its removal") {
		t.Errorf("error %v", err)
	}
	// One in the .git of the repository around a submodule is another repository's too.
	write(t, gitDir, "modules/x", "")
	t.Setenv("GIT_INDEX_FILE", ".git/modules/none")
	stopped(t, options(s, dir), gone)

	for _, file := range []string{filepath.Join(dir, up, "index"), filepath.Join(other, "standards/theirs.md"), filepath.Join(gitDir, "config")} {
		t.Setenv("GIT_INDEX_FILE", file)
		write(t, other, "standards/theirs.md", "no index")
		stopped(t, options(s, dir), "the index that GIT_INDEX_FILE names cannot be read: git ls-files: ")
	}
}
