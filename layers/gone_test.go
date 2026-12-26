package layers

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

const topFile = "top:" + up + ": "

// linked3 is top > mid > leaf, each a submodule of the one above.
func linked3(t *testing.T) *play {
	return newPlay(t, true, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top", children: []string{"leaf"}}, "leaf": {parent: "mid"}})
}

func none(r *member)     { r.children = nil }
func leftLeaf(r *member) { r.left = []string{"leaf"} }

// said is what a check prints, and an error in its place.
func said(t *testing.T, r *Result, err error) []string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return noted(r.Problems)
}

func TestARepositoryIsGone(t *testing.T) {
	p := linked3(t)
	p.exits(0, "top", "mid", "leaf")
	old := p.head["mid"]
	p.change("mid", none)
	p.exits(0, "mid")
	r, err := p.check("top")
	if got, want := said(t, r, err), topFile+"leaf is gone: mid listed it at "+old+", which top pins, and lists it no longer"; !slices.Equal(got, []string{want}) {
		t.Errorf("%q\nwant %q", got, want)
	}
	if len(slices.Compact(slices.Sorted(slices.Values(p.asked)))) != len(p.asked) {
		t.Errorf("read twice: %q", p.asked)
	}
}

func TestBothReleasesStayRed(t *testing.T) {
	free := func(p *play) { p.change("leaf", func(r *member) { r.parent = "" }) }
	for _, first := range []string{"the list", "the leaf"} {
		p := linked3(t)
		if first == "the leaf" {
			free(p)
			p.exits(1, "top")
		}
		p.change("mid", none)
		p.exits(1, "top")
		free(p)
		p.exits(0, "mid", "leaf")
		p.exits(1, "top")
		p.change("top", leftLeaf)
		p.exits(0, "top")
	}
	// By an entry in joining.
	p := linked3(t)
	free(p)
	p.change("mid", func(r *member) { r.joining = []string{"leaf"} })
	p.exits(0, "mid")
	const joins = "leaf:" + up + ": leaf is joining: mid lists it until 2026-12-31, and it does not name mid yet"
	r, err := p.check("top")
	if got := said(t, r, err); !slices.Contains(got, joins) || strings.Contains(strings.Join(got, ""), "is gone") {
		t.Errorf("%q", got)
	}
	p.change("top", leftLeaf)
	r, err = p.check("top")
	if got := said(t, r, err); !slices.Contains(got, joins) || !slices.Contains(got, topFile+"left: leaf is still below top") {
		t.Errorf("with left: %q", got)
	}
}

func TestThePinDoesNotSilence(t *testing.T) {
	p := linked3(t)
	p.change("mid", none)
	p.change("leaf", func(r *member) { r.parent = "" })
	move := func(r *member) { r.pins["mid"] = p.head["mid"] }
	trial := func(want string, how ...func(*member)) {
		t.Helper()
		r, err := p.trial("top", func(r *member) {
			for _, f := range how {
				f(r)
			}
		})
		if got := said(t, r, err); strings.Join(got, "; ") != want && (want == "" || len(got) != 1 || !strings.Contains(got[0], want)) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	const gone, over = topFile + "leaf is gone: mid listed it at ", topFile + "warning: left: leaf is in no list that the default branch of top pins; the entry can go"
	trial(gone)
	trial(gone, move)
	trial("", leftLeaf)
	trial("", leftLeaf, move)
	p.change("top", leftLeaf)
	trial(gone, func(r *member) { r.left = nil }) // before the pin of the default branch has moved
	p.change("top", move)
	trial(over)
	trial("", func(r *member) { r.left = nil })
}

func TestLeftBeforeAndAfter(t *testing.T) {
	const still = topFile + "left: leaf is still below top"
	p := linked3(t)
	p.change("top", leftLeaf) // before it happens
	r, err := p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{still}) {
		t.Errorf("%q", got)
	}
	p.change("mid", none)
	p.exits(0, "top")
	p.change("mid", func(r *member) { r.children = []string{"leaf"} }) // it comes back
	r, err = p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{still}) {
		t.Errorf("%q", got)
	}
	// It says nothing of an entry where it was not asked to look below.
	o := options(p.tree, checkout(t, hub+"top", p.files(p.now["top"])))
	o.Source = p
	expect(t, resolved(t, o).Problems)
	// The checked repository itself, and one of its own list.
	p.change("top", func(r *member) { r.left = []string{"mid"} })
	r, err = p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "left: mid is still below top"}) {
		t.Errorf("%q", got)
	}
}

// deep is top > upper > mid > one and two.
func deep(t *testing.T) *play {
	return newPlay(t, true, map[string]*member{"top": {children: []string{"upper"}}, "upper": {parent: "top", children: []string{"mid"}},
		"mid": {parent: "upper", children: []string{"one", "two"}}, "one": {parent: "mid"}, "two": {parent: "mid"}})
}

func TestEachLayerConfirms(t *testing.T) {
	p := deep(t)
	p.exits(0, "top", "upper", "mid")
	old := p.head["mid"]
	p.change("mid", func(r *member) { r.children = []string{"two"} })
	p.exits(0, "mid")
	p.exits(1, "top", "upper")
	r, err := p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "one is gone: mid listed it at " + old + ", which upper pins, and lists it no longer"}) {
		t.Errorf("%q", got)
	}
	left := func(r *member) { r.left = []string{"one"} }
	p.change("upper", left)
	p.exits(0, "upper")
	p.exits(1, "top")
	p.change("top", left)
	p.exits(0, "top")
}

func TestALayerIsGone(t *testing.T) {
	p := deep(t)
	old := p.head["upper"]
	p.change("upper", none)
	want := topFile + "mid is gone: upper listed it at " + old + ", which top pins, and lists it no longer; below it were one, two"
	r, err := p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{want}) {
		t.Errorf("%q\nwant %q", got, want)
	}
	// What is confirmed, or is below in another place, is not named.
	r, err = p.trial("top", func(r *member) { r.left = []string{"one"} })
	if got := said(t, r, err); !slices.Equal(got, []string{strings.Replace(want, "were one, two", "was two", 1)}) {
		t.Errorf("%q", got)
	}
	p.change("top", func(r *member) { r.left = []string{"mid"} })
	p.exits(0, "top")
	p.change("top", func(r *member) { r.left = nil })
	p.change("one", func(r *member) { r.parent = "upper" })
	p.change("two", func(r *member) { r.parent = "upper" })
	p.change("upper", func(r *member) { r.children = []string{"one", "two"} })
	r, err = p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{strings.TrimSuffix(want, "; below it were one, two")}) {
		t.Errorf("%q", got)
	}
	// What two layers listed is gone when the one that is still there drops it.
	p = newPlay(t, true, map[string]*member{"top": {children: []string{"a"}}, "a": {parent: "top", children: []string{"b", "x"}}, "b": {parent: "a", children: []string{"x"}}, "x": {parent: "b"}})
	p.change("a", none)
	r, err = p.trial("top", func(r *member) { r.left = []string{"b"} })
	if got := said(t, r, err); len(got) != 1 || !strings.HasPrefix(got[0], topFile+"x is gone: a listed it at ") {
		t.Errorf("%q", got)
	}
	// When both drop it, it is gone once.
	p.change("a", func(r *member) { r.children = []string{"b"} })
	p.change("b", none)
	r, err = p.check("top")
	if got := said(t, r, err); len(got) != 1 {
		t.Errorf("%q", got)
	}
	// The checked repository says itself what it takes off its own list.
	p = deep(t)
	r, err = p.trial("top", none)
	if got := said(t, r, err); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

func TestMovesAreNotGone(t *testing.T) {
	p := newPlay(t, true, map[string]*member{"top": {children: []string{"upper", "b"}}, "upper": {parent: "top", children: []string{"a"}}, "a": {parent: "upper", children: []string{"x"}},
		"b": {parent: "top"}, "x": {parent: "a", children: []string{"y"}}, "y": {parent: "x"}})
	p.exits(0, "top", "upper", "a", "b")
	p.change("b", func(r *member) { r.children, r.joining = []string{"x"}, []string{"x"} })
	p.change("x", func(r *member) { r.parent = "b" })
	p.change("b", func(r *member) { r.joining, r.pins["x"] = nil, p.head["x"] })
	p.change("a", none)
	p.exits(0, "top", "a", "b")
	p.exits(1, "upper") // which is above a and not above b
	r, err := p.check("upper")
	if got := said(t, r, err); len(got) != 1 || !strings.HasSuffix(got[0], "and lists it no longer; below it was y") {
		t.Errorf("%q", got)
	}
	p.change("upper", func(r *member) { r.left = []string{"x"} })
	p.exits(0, "upper")
	for range 2 { // before and after the pins of the top move
		r, err := p.check("top")
		if got := said(t, r, err); strings.Contains(strings.Join(got, ""), "gone") {
			t.Errorf("%q", got)
		}
		p.exits(0, "top")
		p.change("top", func(r *member) { r.pins["upper"], r.pins["b"] = p.head["upper"], p.head["b"] })
	}
}

func TestNotApprovedYet(t *testing.T) {
	const isNew = topFile + "warning: new is below top, and in no list that the default branch of top pins yet"
	p := newPlay(t, true, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top"}, "new": {}})
	check := func(want ...string) {
		t.Helper()
		r, err := p.check("top")
		if got := said(t, r, err); !slices.Equal(got, want) {
			t.Errorf("%q", got)
		}
	}
	// A joining that is given up.
	p.change("mid", func(r *member) { r.children, r.joining = []string{"new"}, []string{"new"} })
	r, err := p.check("top")
	if got := said(t, r, err); len(got) != 3 || !slices.Contains(got, isNew) {
		t.Errorf("%q", got)
	}
	p.change("mid", func(r *member) { r.children, r.joining = nil, nil })
	check()
	// One that joined, and leaves again.
	p.change("new", func(r *member) { r.parent = "mid" })
	p.change("mid", func(r *member) { r.children, r.pins = []string{"new"}, map[string]string{} })
	check(isNew)
	p.change("mid", none)
	check()
	p.change("mid", func(r *member) { r.children = []string{"new"} })
	p.change("top", func(r *member) { r.pins["mid"] = p.head["mid"] })
	check()
}

func TestALayerWithNoPin(t *testing.T) {
	const loose = "mid has no pinned commit; a repository that leaves its list is not reported"
	p := newPlay(t, false, map[string]*member{"top": {children: []string{"mid", "side"}}, "mid": {parent: "top", children: []string{"leaf"}}, "leaf": {parent: "mid"}, "side": {parent: "top"}})
	r, err := p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "warning: " + loose}) {
		t.Errorf("%q", got)
	}
	if slices.Contains(p.asked, hub+"top") {
		t.Errorf("asked for %q", p.asked) // there is no pin to look for
	}
	p.change("mid", none)
	r, err = p.check("top")
	if got := said(t, r, err); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

func TestAPinThatCannotBeRead(t *testing.T) {
	p := linked3(t)
	old := p.head["mid"]
	p.change("mid", func(r *member) { r.more = texts{"standards/m.md": "x"} })
	p.fails[old] = true
	want := "cannot check " + hub + "mid: it cannot be read (at " + old + ", which top pins)"
	fails := func(how func(*member)) {
		t.Helper()
		r, err := p.trial("top", how)
		if err == nil || err.Error() != want || len(r.Problems) != 0 {
			t.Errorf("error %v, %q", err, noted(r.Problems))
		}
	}
	fails(func(*member) {})
	move := func(r *member) { r.pins["mid"] = p.head["mid"] }
	fails(move) // the old one is the one that counts
	// The way out.
	p.change("top", none)
	p.exits(0, "top")
	p.change("top", func(r *member) { r.children, r.pins = []string{"mid"}, map[string]string{} })
	p.exits(0, "top")

	// Nor is anything called gone, or left for good, when a part of the tree is not known.
	p = deep(t)
	p.change("mid", func(r *member) { r.children = []string{"two"} })
	p.fails[p.head["two"]] = true
	r, err := p.check("top")
	if err == nil || !strings.Contains(err.Error(), "\ncannot tell whether one is gone: mid listed it at ") || len(r.Problems) != 0 {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
	p = deep(t)
	p.fails[p.head["mid"]] = true
	p.change("mid", func(r *member) { r.more = texts{"standards/m.md": "x"} })
	r, err = p.trial("top", func(r *member) { r.left = []string{"x"} })
	if err == nil || len(r.Problems) != 0 {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
	// Nor when the walk came to a limit.
	p = linked3(t)
	p.change("mid", func(r *member) {
		r.children = nil
		for _, a := range flock("a", mostRepositories) {
			r.loose = append(r.loose, a)
			p.repos[a] = texts{up: parent(hub + "mid")}
		}
	})
	r, err = p.check("top")
	if err == nil || !strings.Contains(err.Error(), "\ncannot tell whether leaf is gone: mid listed it at ") || strings.Contains(strings.Join(noted(r.Problems), ""), "is gone") {
		t.Errorf("error %.500v", err)
	}
	// The default branch itself.
	p = linked3(t)
	p.fails[p.head["top"]] = true
	r, err = p.check("top")
	if err == nil || err.Error() != "cannot check what the default branch pins: "+hub+"top: it cannot be read" || len(r.Problems) != 0 {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
}

func TestTheLimitsOfPinnedCommits(t *testing.T) {
	// Each commit of a layer pins an older one of another, so that a history has no end.
	o := Options{Now: noon("2026-12-25"), Children: true, Dir: checkout(t, hub+"top", texts{up: parent(""), gitmodules: submodule("a", "a", "../a")})}
	id := func(n int) string { return fmt.Sprintf("%040x", n) }
	pin(t, o.Dir, "a", id(1))
	long := false
	source := commits(func(name, commit string) Level {
		own := parent(hub + "top")
		if commit == "" && name == "a" { // which lists nothing now
			return Level{Files: Files{up: []byte(own)}, At: strings.Repeat("f", 40)}
		}
		n := 0
		fmt.Sscanf(commit, "%x", &n)
		if long {
			own = parent(hub+"top", flock(strings.Repeat("x", 200), 900)...)
		}
		return Level{Files: Files{up: []byte(own), gitmodules: []byte(submodule("a", "a", "../a"))}, At: commit, Pins: map[string]string{"a": id(n + 1)}}
	})
	o.Source = source
	run := func(change func(*resolver)) string {
		t.Helper()
		c := newResolver(o)
		change(c)
		r, err := c.run(t.Context(), o)
		if err == nil || r == nil {
			t.Fatalf("result %v, error %v", r, err)
		}
		return err.Error()
	}
	if got := run(func(*resolver) {}); got != "cannot check the tree below top: the rest, after 1,000 pinned commits" {
		t.Errorf("error %.300q", got)
	}
	long = true
	if got := run(func(c *resolver) { c.mostKept = 1 << 20 }); !strings.HasPrefix(got, "cannot check "+hub+"a: the data of the tree is larger than 1 MiB (at ") {
		t.Errorf("error %.300q", got)
	}
}

type commits func(name, commit string) Level

func (f commits) Read(_ context.Context, a schema.Address, commit string) (Level, error) {
	l := f(a.Name(), commit)
	l.withHook()
	return l, nil
}

func TestAPinnedCommitThatListsElsewhere(t *testing.T) {
	// A repository above, and the checked one itself, are not below, whoever listed them.
	p := newPlay(t, true, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top", children: []string{"leaf"}}, "leaf": {parent: "mid", loose: []string{hub + "top", hub + "mid"}}})
	p.change("leaf", func(r *member) { r.loose = nil })
	p.exits(0, "mid", "top")

	// One on a host that is not open is not asked for, at a pinned commit neither.
	const evil = "https://evil.example/org/x"
	p = linked3(t)
	p.change("leaf", func(r *member) {
		r.more = texts{gitmodules: submodule("x", "x", evil)}
		r.pins["x"] = strings.Repeat("e", 40)
	})
	p.change("mid", func(r *member) { r.pins["leaf"] = p.head["leaf"] })
	p.change("top", func(r *member) { r.pins["mid"] = p.head["mid"] })
	p.change("leaf", func(r *member) { r.more = nil })
	r, err := p.check("top")
	if got := said(t, r, err); len(got) != 1 || !strings.HasPrefix(got[0], topFile+"x is gone: leaf listed it at ") {
		t.Errorf("%q", got)
	}
	if strings.Contains(strings.Join(p.asked, " "), "evil") {
		t.Errorf("asked for %q", p.asked)
	}
	// While one is there, nobody knows what is below it.
	p.change("leaf", func(r *member) { r.loose = []string{evil} })
	p.change("mid", none)
	p.change("top", func(r *member) { r.loose = []string{hub + "side"} })
	p.now["side"] = &member{parent: "top", loose: []string{evil}, pins: map[string]string{}}
	p.change("side", func(*member) {})
	r, err = p.check("top")
	if err == nil || !strings.HasPrefix(err.Error(), "cannot tell whether leaf is gone: ") || strings.Contains(strings.Join(noted(r.Problems), ""), "is gone") {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
}

func TestALayerWithAPinAndWithout(t *testing.T) {
	const loose = topFile + "warning: x has no pinned commit; a repository that leaves its list is not reported"
	// One of two that list x pins it, whichever comes first.
	for _, first := range []string{"a", "b"} {
		second := map[string]string{"a": "b", "b": "a"}[first]
		p := newPlay(t, true, map[string]*member{"top": {children: []string{"a", "b"}}, first: {parent: "top", children: []string{"x"}},
			second: {parent: "top", loose: []string{hub + "x"}}, "x": {parent: first, children: []string{"y"}}, "y": {parent: "x"}})
		r, err := p.check("top")
		if got := said(t, r, err); slices.Contains(got, loose) || len(got) == 0 {
			t.Errorf("%s: %q", first, got)
		}
		p.change("x", none)
		r, err = p.check("top")
		if got := said(t, r, err); !strings.Contains(strings.Join(got, ""), "y is gone: x listed it at ") {
			t.Errorf("%s: %q", first, got)
		}
	}
	// A submodule that is new in the working tree has none yet, and that is no fault.
	p := newPlay(t, true, map[string]*member{"top": {}, "x": {parent: "top", children: []string{"y"}}, "y": {parent: "x"}})
	r, err := p.trial("top", func(r *member) { r.children = []string{"x"} })
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "warning: y is below top, and in no list that the default branch of top pins yet"}) {
		t.Errorf("%q", got)
	}
	// One with no pin further down has the warning too.
	p = newPlay(t, true, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top", loose: []string{hub + "x"}}, "x": {parent: "mid", children: []string{"y"}}, "y": {parent: "x"}})
	r, err = p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{loose}) {
		t.Errorf("%q", got)
	}
}
