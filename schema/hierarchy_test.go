package schema

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const hierarchyName = "x/.ygg/guardrails/hierarchy.yaml"

// refusesHierarchy asks that text is refused, with the file and each of the words in the message.
func refusesHierarchy(t *testing.T, text string, words ...string) {
	t.Helper()
	h, err := ParseHierarchy(hierarchyName, []byte(text))
	if err == nil {
		t.Errorf("%q loaded as %+v, want an error", text, h)
		return
	}
	for _, w := range append([]string{hierarchyName}, words...) {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%q: error %q does not hold %q", text, err, w)
		}
	}
	if strings.Contains(err.Error(), "word") {
		t.Errorf("%q: error %q holds the password", text, err)
	}
}

func mustAddress(t *testing.T, s string) Address {
	t.Helper()
	a, err := ParseAddress(s)
	if err != nil {
		t.Fatalf("ParseAddress(%q): %v", s, err)
	}
	return a
}

func TestHierarchyLoads(t *testing.T) {
	const parent, one, two = "https://github.com/o/up", "https://github.com/o/a.git", "ssh://git@git.example:2222/o/b"
	for name, c := range map[string]struct {
		text     string
		parent   string
		children []string
	}{
		"the top of a tree": {"version: 1\n", "", nil},
		"a parent":          {"version: 1\nparent: " + parent + "\n", parent, nil},
		"parent, children":  {"version: 1\nparent: " + parent + "\nchildren:\n  - " + one + "\n  - " + two + "\n", parent, []string{one, two}},
	} {
		dir := t.TempDir()
		writeHierarchy(t, dir, c.text)
		h, err := LoadHierarchy(dir)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := ""
		if h.Parent != nil {
			got = h.Parent.String()
		}
		var children []string
		for _, a := range h.Children {
			children = append(children, a.String())
		}
		if h.Version != 1 || got != c.parent || !slices.Equal(children, c.children) || h.Joining != nil || h.Hosts != nil {
			t.Errorf("%s: loaded %+v", name, h)
		}
	}
	for _, dir := range []string{"", ".ygg", GuardrailsFolder} {
		top := t.TempDir()
		if err := os.MkdirAll(filepath.Join(top, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadHierarchy(top); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("no file, with the folder %q: err = %v, want fs.ErrNotExist", dir, err)
		}
	}
}

func writeHierarchy(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, GuardrailsFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, HierarchyFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHierarchyRefuses(t *testing.T) {
	for _, c := range []struct{ text, key string }{
		{"version: 2\n", "version"},
		{"parent: https://github.com/o/up\n", "version"},
		{"version: \"1\"\n", "version"},
		{"version: 1\nparrent: https://github.com/o/up\n", "parrent"},
		{"version: 1\nparent: \"\"\n", "parent"},
		{"version: 1\nparent:\n", "parent"},
		{"version: 1\nparent: 5\n", "parent"},
		{"version: 1\nchildren:\n", "children"},
		{"version: 1\nchildren: {a: https://github.com/o/a}\n", "children"},
		{"version: 1\nchildren: [https://github.com/o/a, https://github.com/o/b, https://github.com/o/a.git]\n", "children[2]"},
		{"", ""},
		{"- version\n", ""},
	} {
		refusesHierarchy(t, c.text, c.key)
	}
	for _, c := range strictRefusals {
		refusesHierarchy(t, c.text)
	}
	// An address with a password, written as a key: the key is named, without the password.
	const key = `"https://me:word@host/a"`
	refusesHierarchy(t, "version: 1\n"+key+": x\n", "://…@host/a")
	refusesHierarchy(t, "version: 1\n\"https://me:wo/word@host/a\": x\n", "'https://…@host/a'")
	refusesHierarchy(t, "version: 1\n\"https://me:w@o/word@host/a\": x\n", "'https://…@host/a'")
	refusesHierarchy(t, "version: 1\n\"https://host/@scope/x\": x\n", "'https://host/@scope/x'")
	_, err := ParseHierarchy(hierarchyName, []byte("version: 1\n"+key+": x\n"))
	if invalid := (*jsonschema.ValidationError)(nil); !errors.As(err, &invalid) {
		t.Errorf("%v no longer holds the error of the schema, which a caller may ask for", err)
	}
	refusesHierarchy(t, "version: 1\n"+key+": x\n"+key+": y\n", "://…@host/a", "line 3")
	refusesHierarchy(t, "version: 1\njoining: [{repository: https://host/a, until: 2027-01-10, "+key+": x}]\n", "://…@host/a")
}

func TestHierarchyOfManyChildren(t *testing.T) {
	var b strings.Builder // almost as many as a file may hold, in almost as many bytes: a pair costs the most then
	b.WriteString("version: 1\nchildren: [")
	for i := range 9900 {
		fmt.Fprintf(&b, "https://github.com/%s/%d,", strings.Repeat("O", 80), i)
	}
	text := b.String()
	inTime(t, func() {
		if _, err := ParseHierarchy(hierarchyName, []byte(text+"]\n")); err != nil {
			t.Error(err)
		}
	})
	refusesHierarchy(t, text+"ssh://github.com/"+strings.Repeat("o", 80)+"/7]\n", "children[7]")
}

// A list of values of the wrong kind gives one short message, and not one for each of them.
func TestHierarchyOfManyWrongChildren(t *testing.T) {
	_, err := ParseHierarchy(hierarchyName, []byte("version: 1\nchildren: ["+strings.Repeat("1,", 1<<19-20)+"1]\n"))
	if err == nil || !strings.Contains(err.Error(), "10,000 values") || len(err.Error()) > 200 {
		t.Errorf("err = %.200v", err)
	}
}

// refusedAddresses are refused as an address of hierarchy.yaml, before anything could hand one to git.
var refusedAddresses = []string{
	// the scenario of R2
	"ext::sh -c id", "file:///srv/x", "../x", "-u", "http://github.com/a/b", "git@github.com:a/b", "https://me:word@github.com/a/b",
	// no path, another path, a query, a fragment, a character that ends a line
	"https://host", "https://host/", "https://host/a/../b", "https://host/a?b", "https://host/a#b", "https://host/a\nb",
	"https://host//", "https://host/..", "https://host/a//b", "https://host/a/./b", "https://host/a/%2e%2E/b", "https://host/a%zz",
	"https://host/a%2F..%2Fb", "ssh://git@host/a%2F..%2Fb", "ssh://git@host/a%2fb", "ssh://git@host/a%0ab", "https://host/a%ffb", "https://host/a/%2egit",
	"https://host/a\u202eb", "https://host/a\u200bb", "https://host/a%E2%80%AEb",
	"https://host/.git", "https://host/a b", "https://host/a\x00", "https://host/a\u0085b", "https://host/a\xff",
	// a password, a user
	"ssh://me:word@host/a", "ssh://me%3Aword@host/a", "ssh://:word@host/a", "https://word@host/a", "ssh://@host/a", "https://me:word@/a",
	// what ssh would read as an option, and a shell as a command
	"ssh://-oX@host/a", "ssh://git@-host/a", "ssh://`id`@host/a", "ssh://x$(id)/a", "ssh://-host/a", "https://-host/a",
	// a host and a port
	"https:///a", "https://host:/a", "https://host:0/a", "https://host:65536/a", "https://host:8a/a", "https://[::1]/a", "https://hôst/a",
	"https://host./a", "https://a..b/a", "https://.host/a", "https://./a", "https://host.:8443/a",
	// a scheme
	"", "https://", "ssh:/host/a", "HTTPS://host/a", "git://host/a", "ssh+git://host/a", "/srv/x", "host/a", " https://host/a",
}

func TestAddressRefuses(t *testing.T) {
	for _, s := range refusedAddresses {
		if a, err := ParseAddress(s); err == nil {
			t.Errorf("ParseAddress(%q) = %v, want an error", s, a)
		} else if strings.Contains(err.Error(), "word") {
			t.Errorf("ParseAddress(%q): error %q holds the password", s, err)
		}
	}
	quote := func(s string) string { // a YAML string with quotes
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\x00", `\0`, "\u0085", `\N`).Replace(s) + `"`
	}
	for _, s := range refusedAddresses {
		if strings.Contains(s, "\xff") {
			continue // no YAML file holds it: TestStrictYAML
		}
		refusesHierarchy(t, "version: 1\nparent: "+quote(s)+"\n", "parent")
		refusesHierarchy(t, "version: 1\nchildren: [https://github.com/o/a, "+quote(s)+"]\n", "children", "1")
		refusesHierarchy(t, "version: 1\nleft: ["+quote(s)+"]\n", "left")
		refusesHierarchy(t, "version: 1\njoining: [{repository: "+quote(s)+", until: 2027-01-10}]\n", "joining", "0", "repository")
	}
	for _, s := range []string{"ssh://git@host:2222/a", "ssh://host/a", "https://a_b-c.example:65535/a/b/c.git", "https://host/a%20b/_git/c", "https://host/a@b"} {
		if got := mustAddress(t, s).String(); got != s {
			t.Errorf("ParseAddress(%q).String() = %q", s, got)
		}
	}
}

func TestSameRepository(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"https://GitHub.com/A/B.git", "ssh://git@github.com/a/b/", true},
		{"ssh://git@github.com/a/b/", "https://github.com/a/b", true},
		{"https://GitHub.com/A/B.git", "https://github.com/a/b", true},
		{"https://github.com/a/b.git/", "https://github.com/a/b", true},
		{"https://git.example/A/b", "https://git.example/a/b", false},
		{"https://GIT.example/a/b", "https://git.example/a/b.git", true},
		{"https://git.example/a/b", "https://github.com/a/b", false},
		{"https://git.example:8443/a/b", "https://git.example/a/b", false},
		{"https://github.com/a/b", "https://github.com/a/b/c", false},
		{"ssh://git@git.example/%61/b%2Egit", "https://git.example/a/b", true},
		{"https://git.example/a%20b", "https://git.example/a%20B", false},
		{"https://github.com/a/bgit", "https://github.com/a/b", false},
		{"https://github.com/a/\u212a", "https://github.com/a/k", false}, // the Kelvin sign is no K
	} {
		a, b := mustAddress(t, c.a), mustAddress(t, c.b)
		if a.Same(b) != c.want || b.Same(a) != c.want {
			t.Errorf("%s and %s: Same is not %v both ways", c.a, c.b, c.want)
		}
	}
	if (Address{}).Same(Address{}) {
		t.Error("two addresses that are not known are the same repository")
	}
	for s, want := range map[string]string{"https://github.com/o/Odin.git": "Odin", "ssh://git@h/x/y/odin/": "odin", "https://h/a/%6fdin": "odin", "https://h/My%20Project": "My Project", "https://h/a": "a"} {
		if got := mustAddress(t, s).Name(); got != want {
			t.Errorf("Name of %s = %q, want %q", s, got, want)
		}
	}
}

func TestRemoteAddresses(t *testing.T) {
	base := mustAddress(t, "https://github.com/o/a")
	for _, c := range []struct{ s, base, want string }{
		{"git@github.com:a/b.git", "", "git@github.com:a/b.git"},
		{"git@github.com:/a/b.git", "", "git@github.com:/a/b.git"},
		{"git@h:2222/a", "", "git@h:2222/a"},
		{"https://github.com/a/b", "", "https://github.com/a/b"},
		{"ssh://git@host:2222/a", "", "ssh://git@host:2222/a"},
		{"../b.git", "https://github.com/o/a", "https://github.com/o/b.git"},
		{"../b.git", "https://github.com/o/a.git/", "https://github.com/o/b.git"},
		{"../../p/b", "ssh://git@h:2222/o/a", "ssh://git@h:2222/p/b"},
		{"../b.git", "git@h:o/a.git", "git@h:o/b.git"},
		{"../../b", "git@h:o/a", "git@h:b"},
		{"../b", "git@h:/o/a", "git@h:/o/b"},
		{"./b", "https://github.com/o/a", "https://github.com/o/a/b"},
		{"./../b", "https://github.com/o/a", "https://github.com/o/b"},
	} {
		var from Address
		if c.base != "" {
			var err error
			if from, err = ParseRemote(c.base, Address{}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := ParseRemote(c.s, from)
		if err != nil {
			t.Errorf("ParseRemote(%q, %q): %v", c.s, c.base, err)
		} else if got.String() != c.want {
			t.Errorf("ParseRemote(%q, %q) = %s, want %s", c.s, c.base, got, c.want)
		}
	}
	if got, err := ParseRemote("../b.git", base); err != nil || !got.Same(mustAddress(t, "https://github.com/o/b")) {
		t.Errorf("../b.git against %s = %v, %v; want the repository https://github.com/o/b", base, got, err)
	}
	for s, url := range map[string]string{
		"git@git.example:a/b.git": "https://git.example/a/b", "git@git.example:/a/b": "ssh://git@git.example/a/b",
		"git@git.example:a%20b": "https://git.example/a%2520b", // git decodes the path of an address with ://, and no other
	} {
		if a, err := ParseRemote(s, Address{}); err != nil || !a.Same(mustAddress(t, url)) || !mustAddress(t, url).Same(a) {
			t.Errorf("%s and %s are not the same repository (%v)", s, url, err)
		}
	}
	for _, s := range refusedAddresses {
		if s == "../x" || s == "git@github.com:a/b" {
			continue // the two forms that a remote may have
		}
		if a, err := ParseRemote(s, base); err == nil {
			t.Errorf("ParseRemote(%q) = %v, want an error", s, a)
		} else if strings.Contains(err.Error(), "word") {
			t.Errorf("ParseRemote(%q): error %q holds the password", s, err)
		}
	}
	for _, s := range []string{"..", "../", "../..", "../../../b", "../b/../c", "../b?c", "git@-host:a/b", "git@host:", "git@host:../a", "git@host:a\u202eb", "git@host.:a", "git@host://a", "me@host:a/b", "git@h$(id):a", "ext::x"} {
		if a, err := ParseRemote(s, base); err == nil {
			t.Errorf("ParseRemote(%q) = %v, want an error", s, a)
		}
	}
	if a, err := ParseRemote("../b.git", Address{}); err == nil {
		t.Errorf("a relative address with no base = %v, want an error", a)
	}
}

func TestHierarchyThroughALink(t *testing.T) {
	const text = "version: 1\n"
	link := func(t *testing.T, to, at string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, at string
		make     func(t *testing.T, dir, real string)
	}{
		{"the file is a link", HierarchyFile, func(t *testing.T, dir, real string) {
			link(t, filepath.Join(real, HierarchyFile), filepath.Join(dir, HierarchyFile))
		}},
		{"the file is a link to nothing", HierarchyFile, func(t *testing.T, dir, _ string) {
			link(t, "nothing", filepath.Join(dir, HierarchyFile))
		}},
		{".ygg is a link", ".ygg", func(t *testing.T, dir, real string) {
			link(t, filepath.Join(real, ".ygg"), filepath.Join(dir, ".ygg"))
		}},
		{".ygg is a link to nothing", ".ygg", func(t *testing.T, dir, _ string) {
			link(t, "nothing", filepath.Join(dir, ".ygg"))
		}},
		{".ygg/guardrails is a link", GuardrailsFolder, func(t *testing.T, dir, real string) {
			link(t, filepath.Join(real, GuardrailsFolder), filepath.Join(dir, GuardrailsFolder))
		}},
		{"the file is a folder", HierarchyFile, func(t *testing.T, dir, _ string) {
			if err := os.MkdirAll(filepath.Join(dir, HierarchyFile), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{".ygg is a file", ".ygg", func(t *testing.T, dir, _ string) {
			if err := os.WriteFile(filepath.Join(dir, ".ygg"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, real := t.TempDir(), t.TempDir()
			writeHierarchy(t, real, text)
			c.make(t, dir, real)
			h, err := LoadHierarchy(dir)
			switch {
			case err == nil:
				t.Errorf("loaded %+v, want an error", h)
			case errors.Is(err, fs.ErrNotExist):
				t.Errorf("err = %v, which counts as no file", err)
			case !strings.Contains(err.Error(), filepath.Join(dir, c.at)):
				t.Errorf("error %q does not name %s", err, c.at)
			}
		})
	}
}

func TestJoiningLoads(t *testing.T) {
	const entry = "version: 1\njoining:\n  - repository: https://github.com/o/a\n"
	for _, day := range []string{"2027-01-10", `"2027-01-10"`} {
		h, err := ParseHierarchy(hierarchyName, []byte(entry+"    until: "+day+"\n"))
		if err != nil {
			t.Errorf("until: %s: %v", day, err)
		} else if len(h.Joining) != 1 || h.Joining[0].Repository.String() != "https://github.com/o/a" || h.Joining[0].Until != "2027-01-10" {
			t.Errorf("until: %s: loaded %+v", day, h.Joining)
		}
	}
	refusesHierarchy(t, entry, "joining", "until")
	for _, again := range []string{"https://github.com/o/a", "ssh://git@GitHub.com/O/%61.git"} {
		refusesHierarchy(t, entry+"    until: 2027-01-10\n  - {repository: "+again+", until: 2027-01-11}\n", "joining[1].repository", "joining[0]")
	}
	refusesHierarchy(t, "version: 1\njoining: [{until: 2027-01-10}]\n", "joining", "repository")
	refusesHierarchy(t, entry+"    until: 2027-01-10\n    why: x\n", "joining", "why")
	for _, day := range []string{"soon", "2027-02-30", "2027-1-10", "2027-01-10T00:00:00Z", "20270110", `""`} {
		refusesHierarchy(t, entry+"    until: "+day+"\n", "joining", "until")
	}
}

func TestHostsLoad(t *testing.T) {
	h, err := ParseHierarchy(hierarchyName, []byte("version: 1\nhosts: [git.example, git.example:8443]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.Hosts, []string{"git.example", "git.example:8443"}) {
		t.Errorf("loaded %q", h.Hosts)
	}
	for _, host := range []string{"https://git.example", "https://me:word@git.example", "*.example", "-x", "", "git.example/a", "git.example:", "a b", "GIT.example", "git.example.", "git..example"} {
		refusesHierarchy(t, "version: 1\nhosts: [git.example, \""+host+"\"]\n", "hosts", "1")
	}
	refusesHierarchy(t, "version: 1\nhosts: [git.example, git.example]\n", "hosts[1]")
}

func TestLeftLoads(t *testing.T) {
	const one, two = "https://github.com/o/a.git", "ssh://git@git.example:2222/o/b"
	h, err := ParseHierarchy(hierarchyName, []byte("version: 1\nleft:\n  - "+one+"\n  - "+two+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Left) != 2 || h.Left[0].String() != one || h.Left[1].String() != two || h.Children != nil {
		t.Errorf("loaded %+v", h)
	}
	for _, again := range []string{one, "https://GitHub.com/O/A", "ssh://git@github.com/o/a/"} {
		refusesHierarchy(t, "version: 1\nleft: ["+one+", "+two+", "+again+"]\n", "left[2]", "the same repository as left[0]")
	}
	for _, text := range []string{"left:", "left: " + one, "left: [5]", "left: ['']", "left: [{repository: " + one + "}]"} {
		refusesHierarchy(t, "version: 1\n"+text+"\n", "left")
	}
	// A repository may be named there and among the children: that is for the check to judge, not for the file.
	if _, err := ParseHierarchy(hierarchyName, []byte("version: 1\nchildren: ["+one+"]\nleft: ["+one+"]\n")); err != nil {
		t.Error(err)
	}
}
