package layers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

const other = "https://git.example/"

// scopedTo is an exception of the rule for the names.
func scopedTo(rule string, names ...string) string {
	return strings.NewReplacer("RR-13", rule, "[helheim-go, odin, gleipnir]", "["+strings.Join(names, ", ")+"]", "2026-12-22", "2026-12-31").Replace(record)
}

// deepTree is top > mid > leaf > under > lowest, and mid > side.
func deepTree(t *testing.T) *tree {
	return &tree{t: t, repos: map[string]map[string]string{
		hub + "top":    {up: parent("", hub+"mid"), "standards/a.md": "## OU-AA-01 (MUST) x\n"},
		hub + "mid":    {up: parent(hub+"top", hub+"leaf", hub+"side"), "standards/b.md": "## MM-01 (MUST) x\n"},
		hub + "leaf":   {up: parent(hub+"mid", hub+"under")},
		hub + "side":   {up: parent(hub + "mid")},
		hub + "under":  {up: parent(hub + "leaf"), gitmodules: submodule("x", "y", "../lowest")},
		hub + "lowest": {up: parent(hub + "under")},
	}}
}

// from is the check of a repository of the tree, with nothing asked yet.
func (s *tree) from(name string) Options {
	s.t.Helper()
	s.asked = nil
	return options(s, checkout(s.t, hub+name, s.repos[hub+name]))
}

func TestScopeWalk(t *testing.T) {
	s := deepTree(t)
	record := func(holder string, names ...string) {
		s.repos[hub+holder]["standards/"+exceptions] = scopedTo(map[string]string{"top": "OU-AA-01", "mid": "MM-01"}[holder], names...)
	}
	for _, c := range []struct {
		names string
		asked map[string][]string // besides the chain
	}{
		{"mid", nil},
		{"leaf", map[string][]string{"top": {"mid"}}},
		{"under", map[string][]string{"top": {"mid", "leaf"}, "mid": {"leaf"}, "side": {"leaf"}}},
		{"lowest, mid, leaf", map[string][]string{"top": {"mid", "leaf", "side", "under"}, "mid": {"leaf", "side", "under"}, "leaf": {"side", "under"}, "side": {"leaf", "under"}}},
		{"'*'", nil},
	} {
		t.Run(c.names, func(t *testing.T) {
			record("top", c.names)
			for name, chain := range map[string][]string{"top": nil, "mid": {"top"}, "leaf": {"mid", "top"}, "side": {"mid", "top"}} {
				expect(t, resolved(t, s.from(name)).Problems)
				var want []string
				for _, n := range append(chain, c.asked[name]...) {
					want = append(want, hub+n)
				}
				if !slices.Equal(s.asked, want) {
					t.Errorf("from %s asked for %q, want %q", name, s.asked, want)
				}
			}
		})
	}
	record("top", "zz", "leaf")
	for _, name := range []string{"top", "mid", "leaf"} {
		expect(t, resolved(t, s.from(name)).Problems, "top:standards/urd/exceptions.yaml: EX-2026-001: scope zz is not a repo below top")
		if n := len(s.asked); n != 5 && name == "top" || n > 5 {
			t.Errorf("asked for %q", s.asked)
		}
	}
	record("mid", "zy") // two walks read each repository once
	expect(t, resolved(t, s.from("top")).Problems, "scope zz is not a repo below top")
	expect(t, resolved(t, s.from("mid")).Problems, "scope zz is not a repo below top", "duplicate exception ID", "scope zy is not a repo below mid")
	if len(s.asked) != 5 {
		t.Errorf("asked for %q", s.asked)
	}
	// What is above the holder, or beside it, is not below it; nor is the holder itself.
	delete(s.repos[hub+"top"], "standards/"+exceptions)
	for _, name := range []string{"top", "mid"} {
		record("mid", name)
		for _, from := range []string{"mid", "leaf"} {
			expect(t, resolved(t, s.from(from)).Problems, "mid:standards/urd/exceptions.yaml: EX-2026-001: scope "+name+" is not a repo below mid")
		}
	}
	// The files of the checked repository are those of its working tree, for a walk from above too.
	record("mid", "added")
	o := s.from("leaf")
	write(t, o.Dir, up, parent(hub+"mid", hub+"added"))
	expect(t, resolved(t, o).Problems)

	// A tree that turns back on itself ends.
	record("mid", "zz")
	s.repos[hub+"lowest"][up] = parent(hub+"under", hub+"leaf", hub+"mid", hub+"lowest")
	expect(t, resolved(t, s.from("mid")).Problems, "scope zz is not a repo below mid")
}

func TestScopeOfARepositoryThatLeft(t *testing.T) {
	s := deepTree(t)
	s.repos[hub+"mid"]["standards/"+exceptions] = scopedTo("MM-01", "side")
	for _, name := range []string{"mid", "leaf"} {
		expect(t, resolved(t, s.from(name)).Problems)
	}
	s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf")
	for _, name := range []string{"mid", "leaf"} {
		expect(t, resolved(t, s.from(name)).Problems, "mid:standards/urd/exceptions.yaml: EX-2026-001: scope side is not a repo below mid")
	}
}

// unsureOf asks for a check that finds these problems and could not check a scope, and returns what it says of that.
func unsureOf(t *testing.T, o Options, problems ...string) string {
	t.Helper()
	r, err := Resolve(t.Context(), o)
	if err == nil || r == nil {
		t.Fatalf("result %+v, error %v", r, err)
	}
	expect(t, r.Problems, problems...)
	return err.Error()
}

func TestAWalkThatCannotReadAll(t *testing.T) {
	const start = "mid: EX-2026-001: cannot check the scope: zz was not found, and these repositories below mid could not be read: "
	for name, c := range map[string]struct {
		leaf map[string]string // instead of its files; nil when it cannot be read
		want string
	}{
		"it cannot be read":        {nil, "https://github.com/org/leaf: it cannot be read"},
		"a broken hierarchy":       {texts{up: "version: 2\n"}, "https://github.com/org/leaf: " + up + ": "},
		"a link":                   {texts{".ygg": "a link"}, "https://github.com/org/leaf: .ygg: is a symbolic link"},
		"a broken .gitmodules":     {texts{gitmodules: "[submodule \"x\n"}, "https://github.com/org/leaf: .gitmodules: does not parse: bad config line 1"},
		"a submodule with nothing": {texts{gitmodules: "[submodule \"x\"]\n\tpath = y\n"}, `https://github.com/org/leaf: .gitmodules: submodule "x": has no address`},
	} {
		t.Run(name, func(t *testing.T) {
			s := deepTree(t)
			s.repos[hub+"mid"]["standards/"+exceptions] = scopedTo("MM-01", "zz")
			delete(s.repos, hub+"leaf")
			if c.leaf != nil {
				s.repos[hub+"leaf"] = c.leaf
			}
			if got := unsureOf(t, s.from("mid")); !strings.HasPrefix(got, start+c.want) {
				t.Errorf("error %s\nwant  %s", got, start+c.want)
			}
			if !slices.Contains(s.asked, hub+"side") { // the others are still looked at
				t.Errorf("asked for %q", s.asked)
			}
			// A name that a layer lists counts all the same.
			s.repos[hub+"mid"]["standards/"+exceptions] = scopedTo("MM-01", "leaf")
			expect(t, resolved(t, s.from("mid")).Problems)
		})
	}
	// The holder's own list may lack a name too.
	own := deepTree(t)
	own.repos[hub+"top"]["standards/"+exceptions] = scopedTo("OU-AA-01", "zz")
	own.repos[hub+"top"][gitmodules] = "[submodule \"x\n"
	if got := unsureOf(t, own.from("top"), "top:.gitmodules: does not parse"); !strings.HasSuffix(got, hub+"top: .gitmodules: does not parse: bad config line 1") {
		t.Errorf("error %s", got)
	}
	// The top may have no address, so that a relative one below it leads nowhere.
	s := &tree{t: t}
	dir := checkout(t, "", texts{"standards/a.md": "## MM-01 (MUST) x\n", gitmodules: submodule("x", "y", "../side"), "standards/" + exceptions: scopedTo("MM-01", "zz")})
	if got := unsureOf(t, options(s, dir)); !strings.HasSuffix(got, "side: its address is relative to that of folder, which is not known") {
		t.Errorf("error %s", got)
	}
}

func TestHostsOfAWalk(t *testing.T) {
	const line = `: its host git.example is not open to a check from mid: add "- git.example" to hosts: in .ygg/guardrails/hierarchy.yaml of mid`
	hosts := func(text string, names ...string) string {
		return text + "hosts: [" + strings.Join(names, ", ") + "]\n"
	}
	for name, c := range map[string]struct {
		mid, leaf, top string
		where          string // of the repository on another host
		open           bool
	}{
		"closed":                    {parent(hub+"top", hub+"leaf"), parent(hub+"mid", other+"x"), parent("", hub+"mid"), other + "x", false},
		"opened by the holder":      {hosts(parent(hub+"top", hub+"leaf"), "Git.Example"), parent(hub+"mid", other+"x"), parent("", hub+"mid"), other + "x", true},
		"opened below it":           {parent(hub+"top", hub+"leaf"), hosts(parent(hub+"mid", other+"x"), "git.example"), parent("", hub+"mid"), other + "x", false},
		"opened above it":           {parent(hub+"top", hub+"leaf"), parent(hub+"mid", other+"x"), hosts(parent("", hub+"mid"), "git.example"), other + "x", false},
		"the host of a child of it": {parent(hub+"top", hub+"leaf", "ssh://git@GIT.example/y"), parent(hub+"mid", other+"x"), parent("", hub+"mid"), other + "x", true},
		"a child of it":             {parent(hub+"top", other+"x"), parent(hub + "mid"), parent("", hub+"mid"), other + "x", true},
		"its port":                  {hosts(parent(hub+"top", hub+"leaf"), "git.example"), parent(hub+"mid", "https://git.example:443/x"), parent("", hub+"mid"), other + "x", true},
	} {
		t.Run(name, func(t *testing.T) {
			s := &tree{t: t, repos: map[string]map[string]string{
				hub + "top": {up: c.top}, hub + "leaf": {up: c.leaf}, other + "x": {up: parent(hub+"leaf", hub+"found")}, other + "y": {},
				hub + "found": {},
				hub + "mid":   {up: c.mid, "standards/b.md": "## MM-01 (MUST) x\n", "standards/" + exceptions: scopedTo("MM-01", "found")},
			}}
			o := s.from("mid")
			if c.open {
				expect(t, resolved(t, o).Problems)
				return
			}
			if got := unsureOf(t, o); !strings.HasSuffix(got, "could not be read: "+c.where+line) {
				t.Errorf("error %s", got)
			}
			if slices.ContainsFunc(s.asked, func(a string) bool { return strings.Contains(strings.ToLower(a), "git.example") }) {
				t.Errorf("asked for %q", s.asked)
			}
		})
	}
	// Another port is another host.
	s := &tree{t: t, repos: map[string]map[string]string{
		hub + "mid":  {up: hosts(parent("", hub+"leaf"), "git.example"), "standards/b.md": "## MM-01 (MUST) x\n", "standards/" + exceptions: scopedTo("MM-01", "zz")},
		hub + "leaf": {up: parent(hub+"mid", "https://git.example:8443/x")},
	}}
	if got := unsureOf(t, s.from("mid")); !strings.Contains(got, `add "- git.example:8443" to hosts:`) {
		t.Errorf("error %s", got)
	}
	// The holder's own host is open, wherever it is.
	s = &tree{t: t, repos: map[string]map[string]string{
		other + "mid": {up: parent("", hub+"leaf"), "standards/b.md": "## MM-01 (MUST) x\n", "standards/" + exceptions: scopedTo("MM-01", "found")},
		hub + "leaf":  {up: parent(other+"mid", other+"y")}, other + "y": {up: parent(hub+"leaf", other+"found")},
	}}
	expect(t, resolved(t, options(s, checkout(t, other+"mid", s.repos[other+"mid"]))).Problems)
}

// stopping is a tree that is given up at the first repository.
type stopping struct {
	*tree
	stop func()
}

func (s stopping) Read(ctx context.Context, a schema.Address, commit string) (Level, error) {
	s.stop()
	return s.tree.Read(ctx, a, commit)
}

func TestAWalkIsGivenUp(t *testing.T) {
	s := deepTree(t)
	s.repos[hub+"top"]["standards/"+exceptions] = scopedTo("OU-AA-01", "zz")
	o := s.from("top")
	ctx, cancel := context.WithCancel(t.Context())
	o.Source = stopping{s, cancel}
	if r, err := Resolve(ctx, o); r != nil || !errors.Is(err, context.Canceled) || len(s.asked) != 1 {
		t.Errorf("result %+v, error %v, asked for %q", r, err, s.asked)
	}
}
