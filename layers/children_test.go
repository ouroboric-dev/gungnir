package layers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// below is the check of a repository of the tree and of all that is below it.
func (s *tree) below(name string) Options {
	s.t.Helper()
	o := s.from(name)
	o.Children = true
	return o
}

// pin puts the submodule at a path of the index at a commit.
func pin(t *testing.T, dir, path, commit string) {
	t.Helper()
	gitIn(t, filepath.Join(dir, ".git"), nil, "update-index", "--add", "--cacheinfo", submoduleMode+","+commit+","+path)
}

func noted(problems []Problem) []string {
	var all []string
	for _, p := range problems {
		all = append(all, p.String())
	}
	return all
}

func TestTheTreeBelow(t *testing.T) {
	s := deepTree(t)
	r := resolved(t, s.below("top"))
	expect(t, r.Problems)
	if names(r.Chain) != "top" || names(r.Below) != "mid > leaf > under > lowest > side" {
		t.Errorf("chain %s, below %s", names(r.Chain), names(r.Below))
	}
	if len(s.asked) != 5 {
		t.Errorf("asked for %q", s.asked)
	}
	r = resolved(t, s.below("mid"))
	expect(t, r.Problems)
	if names(r.Chain) != "top > mid" || names(r.Below) != "leaf > under > lowest > side" {
		t.Errorf("chain %s, below %s", names(r.Chain), names(r.Below))
	}
	if r = resolved(t, s.from("top")); r.Below != nil || len(s.asked) != 0 {
		t.Errorf("without it: %s, asked for %q", names(r.Below), s.asked)
	}
	r = resolved(t, s.below("lowest"))
	expect(t, r.Problems)
	if len(r.Below) != 0 {
		t.Errorf("below %s", names(r.Below))
	}
	// Two repositories with one name go by their hosts and paths, in one chain or not.
	s.repos[hub+"side"][up] = parent(hub+"mid", "https://github.com/two/leaf")
	s.repos["https://github.com/two/leaf"] = texts{up: parent("")}
	r = resolved(t, s.below("top"))
	expect(t, r.Problems, "github.com/two/leaf:"+up+": its hierarchy.yaml names no parent; side lists it")
	if names(r.Below) != "mid > github.com/org/leaf > under > lowest > side > github.com/two/leaf" {
		t.Errorf("below %s", names(r.Below))
	}
}

func TestALostLink(t *testing.T) {
	for text, want := range map[string]string{
		"":                                    "its hierarchy.yaml names no parent; mid lists it",
		parent("", ""):                        "its hierarchy.yaml names no parent; mid lists it",
		parent("https://git.example/org/mid"): "its hierarchy.yaml names https://git.example/org/mid; mid lists it",
		parent(hub + "top"):                   "its hierarchy.yaml names " + hub + "top; mid lists it",
	} {
		s := deepTree(t)
		s.repos[hub+"leaf"] = texts{"standards/a.md": "## OU-AA-01 (MUST) x\n", gitmodules: submodule("x", "y", "../under")}
		if text != "" {
			s.repos[hub+"leaf"][up] = strings.Replace(text, "children:\n- \n", "", 1)
		}
		// The rest goes on, with the chain by which it was found.
		s.repos[hub+"under"]["standards/a.md"] = "## MM-01 (MUST) x\n"
		r := resolved(t, s.below("top"))
		expect(t, r.Problems, "leaf:"+up+": "+want, "leaf:standards/a.md:1: duplicate rule ID OU-AA-01 (also in top:", "under:standards/a.md:1: duplicate rule ID MM-01 (also in mid:")
		if len(r.Below) != 5 {
			t.Errorf("below %s", names(r.Below))
		}
	}
	s := deepTree(t)
	s.repos[hub+"leaf"][up] = parent("ssh://git@github.com:22/org/mid.git", hub+"under")
	expect(t, resolved(t, s.below("top")).Problems)
}

func TestARuleTwoLevelsDown(t *testing.T) {
	const list = "standards/hvergelmir/pins.yaml"
	s := deepTree(t)
	s.repos[hub+"top"][list], s.repos[hub+"leaf"][list] = "a: [1]\n", "a: [1]\n"
	o := s.below("top")
	expect(t, resolved(t, o).Problems)
	write(t, o.Dir, list, "a: [1, 2]\n")
	expect(t, resolved(t, o).Problems, "leaf:"+list+": ")
	// A problem of a layer is not said again for each repository below it.
	s.repos[hub+"mid"][list] = "a: [1]\n"
	expect(t, resolved(t, o).Problems, "mid:"+list+": ", "leaf:"+list+": ")
	// The rules of a repository go by the name that it has in the end.
	s = deepTree(t)
	s.repos[hub+"side"][up] = parent(hub+"mid", "https://github.com/two/leaf")
	s.repos["https://github.com/two/leaf"] = texts{up: parent(hub+"side", hub+"last"), "standards/l.md": "## LL-01 (MUST) x\n"}
	s.repos[hub+"last"] = texts{up: parent("https://github.com/two/leaf"), "standards/l.md": "## LL-01 (MUST) x\n"}
	expect(t, resolved(t, s.below("top")).Problems, "last:standards/l.md:1: duplicate rule ID LL-01 (also in github.com/two/leaf:standards/l.md:1)")
	// Nor is one of the checked repository, which only a prefix further down brings out.
	s = deepTree(t)
	s.repos[hub+"top"]["standards/a.md"] += "\n## zz-01 x\n"
	expect(t, resolved(t, s.below("top")).Problems)
	s.repos[hub+"leaf"]["standards/a.md"] = "## ZZ-02 (MUST) x\n"
	r := resolved(t, s.below("top"))
	if len(r.Problems) != 1 || r.Problems[0].Level != "top" || r.Problems[0].Where != "standards/a.md:3" {
		t.Errorf("problems %q", noted(r.Problems))
	}
}

func TestAnExpiryBelow(t *testing.T) {
	s := deepTree(t)
	s.repos[hub+"mid"]["standards/"+exceptions] = strings.Replace(scopedTo("MM-01", "leaf"), "2026-12-31", "2026-12-24", 1)
	const want = "mid:standards/urd/exceptions.yaml: %sEX-2026-001: expired after 2026-12-24"
	r := resolved(t, s.below("top"))
	if got := noted(r.Problems); !slices.Equal(got, []string{strings.Replace(want, "%s", "warning: ", 1)}) {
		t.Errorf("from above: %q", got)
	}
	r = resolved(t, s.below("mid"))
	if got := noted(r.Problems); !slices.Equal(got, []string{strings.Replace(want, "%s", "", 1)}) {
		t.Errorf("its own: %q", got)
	}
}

func TestANameThatTwoHave(t *testing.T) {
	s := deepTree(t)
	s.repos[hub+"top"]["standards/"+exceptions] = scopedTo("OU-AA-01", "leaf")
	s.repos[hub+"side"][up] = parent(hub+"mid", "https://github.com/two/leaf")
	s.repos["https://github.com/two/leaf"] = texts{up: parent(hub + "side")}
	expect(t, resolved(t, s.from("top")).Problems)
	expect(t, resolved(t, s.below("top")).Problems, "top:standards/urd/exceptions.yaml: EX-2026-001: scope leaf names two repositories below top, "+hub+"leaf and https://github.com/two/leaf")
	expect(t, resolved(t, s.below("mid")).Problems) // it is for the check of the top

	// Each layer has its own answer.
	s = deepTree(t)
	s.repos[hub+"top"]["standards/"+exceptions] = scopedTo("OU-AA-01", "mid")
	s.repos[hub+"mid"]["standards/"+exceptions] = strings.Replace(scopedTo("MM-01", "mid"), "-001", "-002", 1)
	expect(t, resolved(t, s.below("top")).Problems, "mid:standards/urd/exceptions.yaml: EX-2026-002: scope mid is not a repo below mid")

	// A layer above is not below, also when one below lists it.
	s = deepTree(t)
	s.repos[hub+"mid"]["standards/"+exceptions] = scopedTo("MM-01", "top")
	s.repos[hub+"lowest"][up] = parent(hub+"under", hub+"top")
	expect(t, resolved(t, s.below("mid")).Problems, "mid:standards/urd/exceptions.yaml: EX-2026-001: scope top is not a repo below mid", "lowest:"+up+": lists top, which is above it")
}

func TestThePins(t *testing.T) {
	old, head := strings.Repeat("a", 40), strings.Repeat("1", 40)
	s := deepTree(t)
	s.repos[hub+"top"][up] = parent("")
	s.repos[hub+"top"][gitmodules] = submodule("m", "products/mid", "../mid")
	files := func(change func(texts)) {
		own := texts{up: parent(hub+"top", hub+"leaf", hub+"side"), "standards/b.md": "## MM-01 (MUST) x\n"}
		change(own)
		s.at = map[string]map[string]string{old: own}
	}
	o := s.below("top")
	check := func(want ...string) {
		t.Helper()
		s.asked = nil
		expect(t, resolved(t, o).Problems, want...)
	}
	check(`top:.gitmodules: submodule "m": has no commit in the index`)

	pin(t, o.Dir, "products/mid", head)
	check()
	if slices.ContainsFunc(s.asked, func(a string) bool { return strings.Contains(a, "@") }) {
		t.Errorf("read twice: %q", s.asked)
	}
	pin(t, o.Dir, "products/mid", old)
	files(func(texts) {})
	check()
	if !slices.Contains(s.asked, hub+"mid@"+old) {
		t.Errorf("asked for %q", s.asked)
	}
	const end = " (at aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa, which top pins)"
	files(func(f texts) { f["standards/b.md"] = "## OU-AA-01 (MUST) x\n" })
	check("mid:standards/b.md:1: duplicate rule ID OU-AA-01 (also in top:standards/a.md:1)" + end)
	files(func(f texts) { delete(f, up) })
	check("mid:" + up + ": its hierarchy.yaml names no parent; top lists it" + end)
	files(func(f texts) { f[gitmodules] = "[submodule \"x\n" })
	check("mid:.gitmodules: does not parse: bad config line 1" + end)
	files(func(f texts) { f["standards/z.md"] = "## OU-AA-01 (MUST) x\n" })
	s.repos[hub+"mid"]["standards/z.md"] = "## OU-AA-01 (MUST) x\n" // the same at the head is one problem
	r := resolved(t, o)
	if len(r.Problems) != 1 || strings.Contains(r.Problems[0].Message, "(at ") {
		t.Errorf("problems %q", noted(r.Problems))
	}
	delete(s.repos[hub+"mid"], "standards/z.md")

	// A pin that cannot be read, or not be checked.
	files(func(f texts) { f[".ygg"] = "a link"; delete(f, up) })
	if got := unsureOf(t, o); !strings.HasPrefix(got, "cannot check "+hub+"mid: .ygg: is a symbolic link") || !strings.HasSuffix(got, end) {
		t.Errorf("error %s", got)
	}
	s.at = nil
	if got := unsureOf(t, o); got != "cannot check "+hub+"mid: it cannot be read"+end {
		t.Errorf("error %s", got)
	}
	// What a pin brings out in the checked repository is in its own files, not at the pin.
	write(t, o.Dir, "standards/a.md", "## OU-AA-01 (MUST) x\n\n## zz-01 x\n")
	files(func(f texts) { f["standards/b.md"] = "## ZZ-02 (MUST) x\n" })
	if r = resolved(t, o); len(r.Problems) != 1 || r.Problems[0].Level != "top" || strings.Contains(r.Problems[0].Message, "(at ") {
		t.Errorf("problems %q", noted(r.Problems))
	}
	write(t, o.Dir, "standards/a.md", "## OU-AA-01 (MUST) x\n")

	// A repository at two paths has two pins.
	files(func(texts) {})
	write(t, o.Dir, gitmodules, submodule("m", "products/mid", "../mid")+submodule("n", "x", "../mid.git"))
	check(`top:.gitmodules: submodule "n": has no commit in the index`)
	write(t, o.Dir, gitmodules, submodule("m", "products/mid", "../mid"))

	// A repository with a name that another has goes by its host and path at its pin too.
	s.repos[hub+"side"][up] = parent(hub+"mid", "https://github.com/two/mid")
	s.repos["https://github.com/two/mid"] = texts{up: parent(hub + "side"), gitmodules: "[submodule \"x\n", "standards/r.md": "## TW-1 (MUST) x\n"}
	s.repos[hub+"side"]["standards/r.md"] = "## TW-01 (MUST) x\n"
	files(func(f texts) { delete(f, up) })
	check("github.com/org/mid:"+up+": its hierarchy.yaml names no parent; top lists it"+end, "github.com/two/mid:.gitmodules: does not parse", "github.com/two/mid:standards/r.md:1: ")

	// In a merge that is not done there is no commit yet.
	s = deepTree(t)
	s.repos[hub+"top"][up] = parent("")
	s.repos[hub+"top"][gitmodules] = submodule("m", "mid", "../mid")
	o = s.below("top")
	gitIn(t, filepath.Join(o.Dir, ".git"), strings.NewReader("160000 "+old+" 2\tmid\n160000 "+head+" 3\tmid\n"), "update-index", "--index-info")
	check(`top:.gitmodules: submodule "m": has no commit in the index`)
}

func TestThePinOfACommitInTheMaking(t *testing.T) {
	s := deepTree(t)
	s.repos[hub+"top"][up] = parent("")
	s.repos[hub+"top"][gitmodules] = submodule("m", "mid", "../mid")
	s.at = map[string]map[string]string{strings.Repeat("a", 40): {}}
	o := s.below("top")
	pin(t, o.Dir, "mid", strings.Repeat("1", 40))
	expect(t, resolved(t, o).Problems)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(o.Dir, ".git/next-index-1.lock"))
	pin(t, o.Dir, "mid", strings.Repeat("a", 40))
	const gone = "names no parent; top lists it (at aaaa"
	expect(t, resolved(t, o).Problems, gone)

	// An index in another folder may be that of an umbrella, so the repository's own counts too.
	other := filepath.Join(t.TempDir(), "index")
	t.Setenv("GIT_INDEX_FILE", other)
	pin(t, o.Dir, "mid", strings.Repeat("1", 40))
	expect(t, resolved(t, o).Problems)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(o.Dir, ".git/index"))
	pin(t, o.Dir, "mid", strings.Repeat("a", 40))
	t.Setenv("GIT_INDEX_FILE", other)
	expect(t, resolved(t, o).Problems, gone)
}

func TestAMiddleLayerThatLeft(t *testing.T) {
	s := deepTree(t)
	s.repos[hub+"mid"][up] = parent("", hub+"leaf", hub+"side")
	o := s.from("leaf")
	o.Parent = new("org/mid")
	r := resolved(t, o)
	expect(t, r.Problems)
	if names(r.Chain) != "mid > leaf" {
		t.Errorf("chain %s", names(r.Chain))
	}
	expect(t, resolved(t, s.below("top")).Problems, "mid:"+up+": its hierarchy.yaml names no parent; top lists it")
}

func TestAChildThatCannotBeRead(t *testing.T) {
	for name, c := range map[string]struct {
		leaf map[string]string
		want string
	}{
		"gone":               {nil, "cannot check " + hub + "leaf: it cannot be read"},
		"a link":             {texts{".ygg": "a link"}, "cannot check " + hub + "leaf: .ygg: is a symbolic link"},
		"a broken hierarchy": {texts{up: "version: 2\n"}, "cannot check " + hub + "leaf: " + up + ": "},
	} {
		t.Run(name, func(t *testing.T) {
			s := deepTree(t)
			delete(s.repos, hub+"leaf")
			if c.leaf != nil {
				s.repos[hub+"leaf"] = c.leaf
			}
			o := s.below("top")
			if got := unsureOf(t, o); !strings.HasPrefix(got, c.want) || strings.Contains(got, "\n") {
				t.Errorf("error %s", got)
			}
			s.repos[hub+"side"]["standards/z.md"] = "## OU-AA-01 (MUST) x\n"
			unsureOf(t, o, "side:standards/z.md:1: duplicate rule ID")
			r, _ := Resolve(t.Context(), o)
			if names(r.Below) != "mid > side" {
				t.Errorf("below %s", names(r.Below))
			}
		})
	}
	// Without the address of the checked repository no link to it can be checked.
	s := deepTree(t)
	o := options(s, checkout(t, "", s.repos[hub+"top"]))
	expect(t, resolved(t, o).Problems)
	o.Children = true
	stopped(t, o, "--children: the address of this repository is not known: give --repo")
	o.Flags = Flags{Children: "--down"}
	stopped(t, o, "--down: the address of this repository is not known: set GITHUB_REPOSITORY")
	o = s.below("top")
	t.Setenv("GITHUB_REPOSITORY", "org/other")
	stopped(t, o, "--children: GITHUB_REPOSITORY names")
}

func TestABadChildList(t *testing.T) {
	s := deepTree(t)
	s.repos[hub+"leaf"][gitmodules] = "[submodule \"x\n"
	s.repos[hub+"side"][gitmodules] = "[submodule \"x\"]\n\tpath = y\n"
	expect(t, resolved(t, s.below("top")).Problems, "leaf:.gitmodules: does not parse: bad config line 1", `side:.gitmodules: submodule "x": has no address`)
}

func TestHostsFromAbove(t *testing.T) {
	const far = "https://evil.example/x"
	s := deepTree(t)
	leaf := s.repos[hub+"leaf"][up]
	s.repos[hub+"leaf"][up] = parent(hub+"mid", hub+"under", far)
	s.repos[far] = texts{up: parent(hub + "leaf")}
	closed := func(from string) {
		t.Helper()
		r := resolved(t, s.below(from))
		expect(t, r.Problems, "leaf:"+up+": "+far+": its host evil.example is not open to a check from "+from+`: add "- evil.example" to hosts: in `+up+" of "+from)
		if slices.Contains(s.asked, far) || strings.Contains(names(r.Below), "x") {
			t.Errorf("asked for %q, below %s", s.asked, names(r.Below))
		}
	}
	closed("top")
	const open = "hosts: [Evil.Example]\n"
	mid, top := s.repos[hub+"mid"][up], s.repos[hub+"top"][up]
	s.repos[hub+"mid"][up] = mid + open
	closed("top")
	expect(t, resolved(t, s.below("mid")).Problems)
	if !slices.Contains(s.asked, far) {
		t.Errorf("asked for %q", s.asked)
	}
	s.repos[hub+"mid"][up], s.repos[hub+"top"][up] = mid, top+open
	expect(t, resolved(t, s.below("top")).Problems)
	if !slices.Contains(s.asked, far) {
		t.Errorf("asked for %q", s.asked)
	}
	// A scope in the middle layer asks for no more than the top opens.
	s.repos[hub+"mid"][up], s.repos[hub+"top"][up] = mid+open, top
	s.repos[hub+"mid"]["standards/"+exceptions] = scopedTo("MM-01", "zz")
	if got := unsureOf(t, s.below("top"), "its host evil.example is not open to a check from top"); !strings.HasPrefix(got, "mid: EX-2026-001: cannot check the scope: zz") || slices.Contains(s.asked, far) {
		t.Errorf("error %s, asked for %q", got, s.asked)
	}
	delete(s.repos[hub+"mid"], "standards/"+exceptions)
	s.repos[hub+"mid"][up] = mid
	// In a submodule it is that file which holds it.
	s.repos[hub+"top"][up], s.repos[hub+"leaf"][up] = top, leaf
	s.repos[hub+"leaf"][gitmodules] = submodule("x", "y", far)
	expect(t, resolved(t, s.below("top")).Problems, "leaf:.gitmodules: "+far+": its host evil.example")
}

func TestFoundTwice(t *testing.T) {
	const under = ":" + up + ": its hierarchy.yaml names " + hub + "mid; side lists it"
	s := deepTree(t)
	s.repos[hub+"side"][up] = parent(hub+"mid", hub+"leaf")
	s.repos[hub+"side"]["standards/s.md"] = "## SS-01 (MUST) x\n"
	s.repos[hub+"under"]["standards/s.md"] = "## SS-01 (MUST) x\n"
	r := resolved(t, s.below("top"))
	// It is read once, and checked under each layer that lists it, with what is below it.
	expect(t, r.Problems, "side:"+up+": leaf is listed twice, by mid and by side", "leaf"+under, "under:standards/s.md:1: duplicate rule ID SS-01 (also in side:")
	if names(r.Below) != "mid > leaf > under > lowest > side" || len(s.asked) != 5 {
		t.Errorf("below %s, asked for %q", names(r.Below), s.asked)
	}

	// Once in each list of one layer is once.
	s = deepTree(t)
	s.repos[hub+"mid"][gitmodules] = submodule("x", "y", "ssh://git@github.com/org/leaf.git")
	expect(t, resolved(t, s.below("top")).Problems)

	// The users of ssh do not count, though ~ is another folder for each.
	s = &tree{t: t, repos: map[string]map[string]string{
		hub + "top": {up: parent("", hub+"a", hub+"b") + "hosts: [h.example]\n"},
		hub + "a":   {up: parent(hub+"top", "ssh://alice@h.example/~/x")}, hub + "b": {up: parent(hub+"top", "ssh://bob@h.example/~/x")},
		"ssh://alice@h.example/~/x": {up: parent(hub + "a")},
	}}
	expect(t, resolved(t, s.below("top")).Problems, "b:"+up+": x is listed twice, by a and by b", "x:"+up+": its hierarchy.yaml names "+hub+"a; b lists it")

	// Layers that list one another end.
	for name, want := range map[string]string{"lowest": "lowest:" + up + ": lists itself", "leaf": "lowest:" + up + ": lists leaf, which is above it",
		"mid": "lowest:" + up + ": lists mid, which is above it", "top": "lowest:" + up + ": lists top, which is above it"} {
		s = deepTree(t)
		s.repos[hub+"lowest"][up] = parent(hub+"under", hub+name)
		for _, from := range []string{"top", "mid"} {
			expect(t, resolved(t, s.below(from)).Problems, want)
		}
		if len(s.asked) != 5 {
			t.Errorf("asked for %q", s.asked)
		}
	}
	// The ways through a tree that lists everything twice are too many to check.
	s = &tree{t: t, repos: map[string]map[string]string{hub + "top": {up: parent("", hub+"a0", hub+"b0")}}}
	for n := range 12 {
		next := []string{fmt.Sprintf("%sa%d", hub, n+1), fmt.Sprintf("%sb%d", hub, n+1)}
		s.repos[fmt.Sprintf("%sa%d", hub, n)], s.repos[fmt.Sprintf("%sb%d", hub, n)] = texts{up: parent("", next...)}, texts{up: parent("", next...)}
	}
	s.repos[hub+"a12"], s.repos[hub+"b12"] = texts{}, texts{}
	r, err := Resolve(t.Context(), s.below("top"))
	if err == nil || r == nil || !strings.Contains(err.Error(), "cannot check the tree below top: the rest, after 1,000 chains") {
		t.Errorf("error %v", err)
	}
}

func TestACancelledWalk(t *testing.T) {
	h := serve(t)
	home, config := os.Getenv("HOME"), os.Getenv("GIT_CONFIG_GLOBAL")
	a := func(name string) string { return h.address(t, name).String() }
	h.commit(t, "one", files(texts{up: parent(a("top"))}))
	h.commit(t, "two", files(texts{up: parent(a("top"))}))
	dir := checkout(t, a("top"), texts{up: parent("", a("one"), a("two"))})
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	expect(t, resolved(t, Options{Dir: dir, Children: true}).Problems)

	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	h.hangs.Store(true)
	before := h.fetches.Load()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { <-h.hung; cancel() }()
	if r, err := Resolve(ctx, Options{Dir: dir, Children: true}); r != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("result %+v, error %v", r, err)
	}
	select {
	case <-h.left:
	case <-time.After(20 * time.Second):
		t.Error("the child of git still runs")
	}
	if n := h.fetches.Load() - before; n != 1 {
		t.Errorf("%d repositories were asked for", n)
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

func TestTheLimitOfOneLayer(t *testing.T) {
	h := serve(t)
	h.commit(t, "top", layer("a: 1\n"))
	h.front.Store(front(func(http.ResponseWriter, *http.Request) bool { time.Sleep(900 * time.Millisecond); return false }))
	s := newGitSource()
	if s.whole != 2*time.Minute {
		t.Errorf("the limit is %s", s.whole)
	}
	s.whole = 2 * time.Second
	start := time.Now()
	refused(t, s, h.address(t, "top"), "", h.address(t, "top").String()+": it was not read within 2s")
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("it took %s", took)
	}
	s.whole = time.Minute
	if _, err := s.Read(t.Context(), h.address(t, "top"), ""); err != nil {
		t.Errorf("with more time: %v", err)
	}
}

func TestTheLimitsOfTheTree(t *testing.T) {
	const start = "cannot check the tree below top: "
	top := func(children ...string) Options {
		return Options{Dir: checkout(t, hub+"top", texts{up: parent("", children...)}), Now: noon("2026-12-24"), Children: true}
	}
	// Too many repositories.
	o := top(flock("a", 1000)...)
	o.Source = answers(func(_ context.Context, a schema.Address) (Level, error) {
		if a.Name() == "a7" {
			return Level{Files: Files{up: []byte(parent(hub+"top", hub+"b"))}}, nil
		}
		return Level{Files: Files{up: []byte(parent(hub + "top"))}}, nil
	})
	if got := unsureOf(t, o); got != start+"the rest, after 1,000 repositories" {
		t.Errorf("error %s", got)
	}
	// A chain that is too long.
	o = top(hub + "a0")
	o.Source = answers(func(_ context.Context, a schema.Address) (Level, error) {
		var n int
		if _, err := fmt.Sscanf(a.Name(), "a%d", &n); err != nil {
			return Level{}, err
		}
		above := hub + "top"
		if n > 0 {
			above = fmt.Sprintf("%sa%d", hub, n-1)
		}
		return Level{Files: Files{up: []byte(parent(above, fmt.Sprintf("%sa%d", hub, n+1)))}}, nil
	})
	if got := unsureOf(t, o); !strings.Contains(got, start+"a chain of more than 100 repositories") {
		t.Errorf("error %s", got)
	}
	// Too much data. What a rule file holds besides its rules is not kept.
	list, text := []byte("a: "+strings.Repeat("x", 1<<20-10)+"\n"), []byte("## AA-01 (MUST) x\n"+strings.Repeat("x", 1<<20-100))
	o = top(flock("a", 3)...)
	files := func(path string, data []byte) Files {
		f := Files{up: []byte(parent(hub + "top"))}
		for n := range 7 {
			f[fmt.Sprintf(path, n)] = data
		}
		return f
	}
	o.Source = answers(func(context.Context, schema.Address) (Level, error) {
		return Level{Files: files("standards/%d.yaml", list)}, nil
	})
	c := newResolver(o)
	if c.mostKept != 64<<20 {
		t.Errorf("the limit is %d", c.mostKept)
	}
	c.mostKept = 15 << 20
	if _, err := c.run(t.Context(), o); err == nil || err.Error() != "cannot check "+hub+"a2: the data of the tree is larger than 15 MiB" {
		t.Errorf("error %v", err)
	}
	o.Source = answers(func(_ context.Context, a schema.Address) (Level, error) {
		f := files("standards/x%d.txt", nil)
		f["standards/a.md"] = bytes.Replace(text, []byte("AA"), []byte("A"+strings.ToUpper(string(rune('a'+a.Name()[1]-'0')))), 1)
		return Level{Files: f}, nil
	})
	c = newResolver(o)
	r, err := c.run(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, r.Problems)
	if c.kept != 0 || len(r.Below) != 3 || r.Below[0].Files != nil || len(c.known[key(r.Below[0].Addr)].level.Files) != 0 || len(c.known[key(r.Below[0].Addr)].level.parsed.rules) != 1 {
		t.Errorf("kept %d bytes, below %s", c.kept, names(r.Below))
	}
	// Too long.
	o.Source = answers(func(ctx context.Context, a schema.Address) (Level, error) {
		if a.Name() == "a2" {
			<-ctx.Done()
		}
		return Level{Files: Files{up: []byte(parent(hub + "top"))}}, ctx.Err()
	})
	c = newResolver(o)
	c.walkLimit = 2 * time.Second
	if r, err := c.run(t.Context(), o); r == nil || err == nil || !strings.HasPrefix(err.Error(), start+"the rest, after 2s") {
		t.Errorf("result %v, error %v", r, err)
	}
	// The time may end between the pins.
	o = top()
	write(t, o.Dir, gitmodules, submodule("a", "a", hub+"a.git")+submodule("b", "b", hub+"a"))
	pin(t, o.Dir, "a", strings.Repeat("a", 40))
	pin(t, o.Dir, "b", strings.Repeat("b", 40))
	asked := 0
	c = newResolver(o)
	c.walkLimit = 2 * time.Second
	c.source = answers(func(ctx context.Context, _ schema.Address) (Level, error) {
		if asked++; asked == 2 { // the first pin
			<-ctx.Done()
		}
		return Level{Files: Files{up: []byte(parent(hub + "top"))}}, nil
	})
	if _, err := c.run(t.Context(), o); err == nil || err.Error() != start+"the rest, after 2s" || asked != 2 {
		t.Errorf("asked for %d, error %v", asked, err)
	}
}
