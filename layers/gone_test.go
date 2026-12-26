package layers

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

const topFile = "top:" + up + ": "

// linked3 is top > mid > leaf, each a submodule of the one above.
func linked3(t *testing.T) *play {
	return newPlay(t, true, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top", children: []string{"leaf"}}, "leaf": {parent: "mid"}})
}

// confirm is the end of the message for a repository that is gone.
func confirm(name string) string {
	return `; when that is right, add the line "- ` + hub + name + `.git" to left:`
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
	if got, want := said(t, r, err), topFile+"leaf is gone: mid listed it at "+old+", which top pins, and lists it no longer"+confirm("leaf"); !slices.Equal(got, []string{want}) {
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
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "one is gone: mid listed it at " + old + ", which upper pins, and lists it no longer" + confirm("one")}) {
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
	want := topFile + "mid is gone: upper listed it at " + old + ", which top pins, and lists it no longer; below it were one, two" + confirm("mid")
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
	if got := said(t, r, err); !slices.Equal(got, []string{strings.Replace(want, "; below it were one, two", "", 1)}) {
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
	if got := said(t, r, err); len(got) != 1 || !strings.HasSuffix(got[0], "and lists it no longer; below it was y"+confirm("x")) {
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
	if !slices.Contains(p.asked, hub+"top") { // the default branch may have a pin where the working tree has none
		t.Errorf("asked for %q", p.asked)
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
	fails := func(how func(*member), warnings int) {
		t.Helper()
		r, err := p.trial("top", how)
		if err == nil || err.Error() != want || len(r.Problems) != warnings || warnings == 1 && !r.Problems[0].Warning {
			t.Errorf("error %v, %q", err, noted(r.Problems))
		}
	}
	fails(func(*member) {}, 0)
	move := func(r *member) { r.pins["mid"] = p.head["mid"] }
	fails(move, 1) // the old one is the one that counts, and the move cannot be compared with it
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
	long, last := false, 1<<30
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
		if n == last { // it lists nothing
			return Level{Files: Files{up: []byte(own)}, At: commit}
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
	last = 1000
	if r, err := Resolve(t.Context(), o); err != nil || len(withoutPins(r.Problems)) != 0 {
		t.Errorf("1,000 commits: error %v", err)
	}
	last = 1001
	if got := run(func(*resolver) {}); got != "cannot check the tree below top: the rest, after 1,000 pinned commits" {
		t.Errorf("error %.300q", got)
	}
	long, last = true, 1<<30
	if got := run(func(c *resolver) { c.mostKept = 1 << 20 }); !strings.HasPrefix(got, "cannot check "+hub+"a: the data of the tree is larger than 1 MiB (at ") {
		t.Errorf("error %.300q", got)
	}
}

func TestWhyAListIsNotWholeIsCounted(t *testing.T) {
	c := newResolver(Options{})
	c.mostKept = 1000
	n := &node{}
	n.holes.add(strings.Repeat("x", 600))
	if err := c.keepLists(n); err != nil {
		t.Error(err)
	}
	if err := c.keepLists(n); err == nil {
		t.Error("no limit")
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

// notWhole asks for one warning alone, which says that a list is not all known.
func notWhole(t *testing.T, r *Result, err error, what, why string) {
	t.Helper()
	got := said(t, r, err)
	if len(got) != 1 || !strings.HasPrefix(got[0], topFile+"warning: not all that "+what+" is known (") || !strings.Contains(got[0], why) ||
		!strings.HasSuffix(got[0], "); a repository that left its list is not reported") {
		t.Errorf("%q, want %q", got, what)
	}
}

func TestAnApprovedListThatIsWrong(t *testing.T) {
	const refused = "file:///x"
	var tooMany strings.Builder
	for n := range mostChildren + 1 {
		tooMany.WriteString(submodule(fmt.Sprint(n), fmt.Sprint(n), "../a"))
	}
	mend := func(r *member) { r.more, r.children = nil, []string{"mid"} }
	// The default branch lists mid in a way that the check cannot read, and the pull request mends it. It has to pass.
	for text, why := range map[string]string{"[submodule\n": ".gitmodules: does not parse", submodule("mid", "mid", refused): `submodule "mid": `,
		"a link": ".gitmodules: is a symbolic link", tooMany.String(): "lists more than 1,000 repositories"} {
		p := linked3(t)
		p.change("top", func(r *member) { r.more, r.children = texts{gitmodules: text}, nil })
		p.change("mid", none)
		r, err := p.trial("top", mend)
		notWhole(t, r, err, "the default branch of top lists", why)
		// Nor is it said that an entry can go, or that a repository is new.
		p = linked3(t)
		p.change("top", func(r *member) { r.more, r.children = texts{gitmodules: text}, nil })
		r, err = p.trial("top", func(r *member) { mend(r); r.left = []string{"x"} })
		notWhole(t, r, err, "the default branch of top lists", why)
	}
	// The same at a commit that it pins.
	for text, why := range map[string]string{"[submodule\n": ".gitmodules: does not parse", submodule("leaf", "leaf", refused): `submodule "leaf": `} {
		p := linked3(t)
		p.change("mid", func(r *member) { r.more, r.children = texts{gitmodules: text}, nil })
		old := p.head["mid"]
		p.change("top", func(r *member) { r.pins["mid"] = old })
		p.change("mid", func(r *member) { r.more = nil })
		p.change("leaf", func(r *member) { r.parent = "" })
		r, err := p.trial("top", func(r *member) { r.pins["mid"] = p.head["mid"] })
		notWhole(t, r, err, "mid lists at "+old+", which top pins,", why)
		// Also when the check of the pins has read it.
		r, err = p.check("top")
		if got := said(t, r, err); !strings.Contains(strings.Join(got, ""), "warning: not all that mid lists at "+old) {
			t.Errorf("%q", got)
		}
	}
	// Its hierarchy.yaml names no commit, so nothing is lost with it.
	p := linked3(t)
	p.change("top", func(*member) {})
	p.repos[hub+"top"][up] = "a link"
	r, err := p.check("top")
	if got := said(t, r, err); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

func TestASubmoduleThatBecomesAnEntry(t *testing.T) {
	// The default branch still pins it, so what left its list is seen.
	p := linked3(t)
	p.change("mid", none)
	r, err := p.trial("top", func(r *member) { r.children, r.loose = nil, []string{hub + "mid"} })
	if got := said(t, r, err); len(got) != 1 || !strings.HasPrefix(got[0], topFile+"leaf is gone: mid listed it at ") {
		t.Errorf("%q", got)
	}
}

func TestASubmoduleWithNoCommit(t *testing.T) {
	const end = "; a repository that left its list is not reported"
	p := linked3(t)
	p.pinned[p.head["top"]] = map[string]string{}
	p.change("mid", none)
	r, err := p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "warning: the default branch of top lists mid with no commit" + end}) {
		t.Errorf("%q", got)
	}
	if n := len(slices.DeleteFunc(slices.Clone(p.asked), func(a string) bool { return a != hub+"mid" })); n != 1 { // no commit is not the head
		t.Errorf("asked for %q", p.asked)
	}
	// Once, when it has children too.
	p = linked3(t)
	p.pinned[p.head["top"]] = map[string]string{}
	r, err = p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "warning: the default branch of top lists mid with no commit" + end}) {
		t.Errorf("%q", got)
	}
	// Further down.
	p = deep(t)
	old := p.head["upper"]
	p.pinned[old] = map[string]string{}
	p.change("mid", none)
	r, err = p.check("top")
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "warning: upper lists mid with no commit at " + old + ", which top pins" + end}) {
		t.Errorf("%q", got)
	}
}

func TestAListWithNoCommitThatDoesNotMatter(t *testing.T) {
	check := func(want []string, r *Result, err error) {
		t.Helper()
		var got []string
		for _, text := range said(t, r, err) {
			if strings.Contains(text, " with no commit") {
				got = append(got, strings.TrimPrefix(text, topFile+"warning: "))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	// One that the checked repository takes off its own list.
	p := newPlay(t, true, map[string]*member{"top": {children: []string{"mid", "old"}}, "mid": {parent: "top"}, "old": {parent: "top"}})
	p.pinned[p.head["top"]] = map[string]string{"mid": p.head["mid"]}
	r, err := p.trial("top", func(r *member) { r.children = []string{"mid"} })
	check(nil, r, err)
	// One above.
	p = linked3(t)
	p.change("mid", func(r *member) { r.more = texts{gitmodules: submodule("top", "top", "../top")} })
	p.change("top", func(r *member) { r.pins["mid"] = p.head["mid"] })
	p.change("mid", func(r *member) { r.more = nil })
	r, err = p.check("top")
	check(nil, r, err)
	// One that two layers list: it is named once, and not at all when one of them pins it.
	p = newPlay(t, true, map[string]*member{"top": {children: []string{"a", "b"}}, "a": {parent: "top", children: []string{"x"}}, "b": {parent: "top", children: []string{"x"}}, "x": {parent: "a"}})
	p.pinned[p.head["b"]] = map[string]string{}
	r, err = p.check("top")
	check(nil, r, err)
	p.pinned[p.head["a"]] = map[string]string{}
	r, err = p.check("top")
	check([]string{"a lists x with no commit at " + p.head["a"] + ", which top pins; a repository that left its list is not reported"}, r, err)
}

func TestWhatIsReadOfTheApprovedTree(t *testing.T) {
	// A commit that is the head is not read again.
	p := linked3(t)
	p.exits(0, "top")
	if slices.ContainsFunc(p.asked, func(a string) bool { return strings.Contains(a, "@") }) {
		t.Errorf("asked for %q", p.asked)
	}
	// Nor is one that two layers pin.
	p = newPlay(t, true, map[string]*member{"top": {children: []string{"a", "b"}}, "a": {parent: "top", children: []string{"x"}}, "b": {parent: "top", children: []string{"x"}}, "x": {parent: "a"}})
	old := p.head["x"]
	p.change("x", func(r *member) { r.more = texts{"standards/m.md": "x"} })
	if _, err := p.check("top"); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, a := range p.asked {
		if a == hub+"x@"+old {
			count++
		}
	}
	if count != 1 {
		t.Errorf("asked for %q", p.asked)
	}
	// While a list of now is not whole, nobody knows what is gone.
	p = linked3(t)
	p.change("mid", func(r *member) { r.children, r.more = nil, texts{gitmodules: submodule("leaf", "leaf", "file:///x")} })
	r, err := p.check("top")
	if err == nil || !strings.HasPrefix(err.Error(), "cannot tell whether leaf is gone: ") || strings.Contains(strings.Join(noted(r.Problems), ""), "is gone") {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
}

func TestPinsThatLookAlike(t *testing.T) {
	// a and b stand at one commit, as a fork and its origin may, and each lists another. The two pin each other for ever.
	one, two := strings.Repeat("a", 40), strings.Repeat("b", 40)
	o := Options{Now: noon("2026-12-25"), Children: true, Dir: checkout(t, hub+"top", texts{up: parent(""), gitmodules: submodule("a", "a", "../a") + submodule("b", "b", "../b")})}
	pin(t, o.Dir, "a", one)
	pin(t, o.Dir, "b", one)
	o.Source = commits(func(name, commit string) Level {
		if name == "top" {
			return Level{Files: Files{up: []byte(parent("")), gitmodules: []byte(submodule("a", "a", "../a") + submodule("b", "b", "../b"))}, Pins: map[string]string{"a": one, "b": one}}
		}
		if commit == "" || name[0] == 'x' {
			return Level{Files: Files{up: []byte(parent(hub + "top"))}, At: two}
		}
		other := map[string]string{"a": "b", "b": "a"}[name]
		return Level{Files: Files{up: []byte(parent(hub + "top")), gitmodules: []byte(submodule(other, other, "../"+other) + submodule("x", "x", "../x"+name))},
			At: commit, Pins: map[string]string{other: one, "x": two}}
	})
	r, err := Resolve(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"xa is gone: a listed it at ", "xb is gone: b listed it at "} {
		if !strings.Contains(strings.Join(noted(r.Problems), ""), topFile+want) {
			t.Errorf("no %q in %q", want, noted(r.Problems))
		}
	}
}

func TestTheTimeOfTheApprovedTree(t *testing.T) {
	p := linked3(t)
	o := options(p.tree, checkout(t, hub+"top", p.files(p.now["top"])))
	pin(t, o.Dir, "mid", p.head["mid"])
	o.Children = true
	o.Source = answers(func(ctx context.Context, a schema.Address) (Level, error) {
		if a.Name() == "top" { // its default branch is read last
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Second):
			}
			return Level{}, fmt.Errorf("%s: too late", a)
		}
		return p.Read(ctx, a, "")
	})
	c := newResolver(o)
	c.walkLimit = 2 * time.Second
	if _, err := c.run(t.Context(), o); err == nil || err.Error() != "cannot check the tree below top: the rest, after 2s" {
		t.Errorf("error %v", err)
	}
}

// fewer is the warning for a pin of mid that lists fewer repositories than that of the default branch.
func fewer(usual, here, names string) string {
	return topFile + "warning: the pin of mid here is " + here + "; the default branch pins " + usual + ", which also lists " + names
}

func TestAPinThatMovesToAShorterList(t *testing.T) {
	// The head of mid lists leaf, so it is still below; the commit to which the pin goes back does not.
	p := linked3(t)
	all := p.head["mid"]
	p.change("mid", none)
	short := p.head["mid"]
	p.change("mid", func(r *member) { r.children = []string{"leaf"} })
	back := func(r *member) { r.pins["mid"] = short }
	r, err := p.trial("top", back)
	if got := said(t, r, err); !slices.Equal(got, []string{fewer(all, short, "leaf (still below)")}) {
		t.Errorf("%q", got)
	}
	// Both ways of the pin that lose nothing say nothing.
	p.change("top", back)
	p.exits(0, "top")
	r, err = p.trial("top", func(r *member) { r.pins["mid"] = all })
	if got := said(t, r, err); slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "the pin of mid") }) {
		t.Errorf("%q", got)
	}
	// left confirms that a repository goes, but while it is below that is a problem of its own.
	p = linked3(t)
	all = p.head["mid"]
	p.change("mid", none)
	short = p.head["mid"]
	r, err = p.trial("top", func(r *member) { back(r); leftLeaf(r) })
	if got := said(t, r, err); len(got) != 0 {
		t.Errorf("%q", got)
	}
	// One that is gone is a problem, and is not told twice.
	r, err = p.trial("top", back)
	if got := said(t, r, err); !slices.Equal(got, []string{topFile + "leaf is gone: mid listed it at " + all + ", which top pins, and lists it no longer" + confirm("leaf")}) {
		t.Errorf("%q", got)
	}
}

// On a branch that is behind, the default branch has the newer pin, and nothing moves back.
func TestAPinOfABranchThatIsBehind(t *testing.T) {
	p := newPlay(t, true, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top"}, "leaf": {parent: "mid"}})
	old := p.head["mid"]
	p.change("mid", func(r *member) { r.children = []string{"leaf"} })
	p.change("top", func(r *member) { r.pins["mid"] = p.head["mid"] })
	r, err := p.trial("top", func(r *member) { r.pins["mid"] = old })
	if got := said(t, r, err); !slices.Equal(got, []string{fewer(p.head["mid"], old, "leaf (still below)")}) {
		t.Errorf("%q", got)
	}
}

// A child at two paths has two pins. What one of them still lists is not lost.
func TestAChildWithTwoPins(t *testing.T) {
	p := linked3(t)
	all := p.head["mid"]
	p.change("top", func(r *member) {
		r.more, r.pins["again"] = texts{gitmodules: submodule("again", "again", "../mid")}, all
	})
	p.change("mid", none)
	short := p.head["mid"]
	p.change("mid", func(r *member) { r.children = []string{"leaf"} })
	for name, c := range map[string]struct {
		mid, again string
		want       []string
	}{
		"one":       {short, all, nil},
		"the other": {all, short, nil},
		"both":      {short, short, []string{fewer(all, short, "leaf (still below)")}},
	} {
		r, err := p.trial("top", func(r *member) { r.pins["mid"], r.pins["again"] = c.mid, c.again })
		if got := said(t, r, err); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
	p.fails[short] = true
	r, err := p.trial("top", func(r *member) { r.pins["again"] = short })
	if err == nil || !slices.ContainsFunc(noted(r.Problems), func(s string) bool {
		return strings.HasSuffix(s, "that the default branch pins at "+all+": "+hub+"mid: it cannot be read")
	}) {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
	// The pin that is as before is not named.
	delete(p.fails, short)
	p.change("top", func(r *member) { r.pins["again"] = short })
	p.change("mid", func(r *member) { r.children, r.more = nil, texts{"standards/m.md": "x"} })
	other := p.head["mid"]
	p.change("mid", func(r *member) { r.children = []string{"leaf"} })
	r, err = p.trial("top", func(r *member) { r.pins["mid"] = other })
	if got := said(t, r, err); !slices.Equal(got, []string{fewer(all, other, "leaf (still below)")}) {
		t.Errorf("%q", got)
	}
}

func TestAPinThatLosesSeveral(t *testing.T) {
	children := []string{"a", "b", "c"}
	p := newPlay(t, true, map[string]*member{"top": {children: []string{"mid", "side"}}, "mid": {parent: "top", children: children}, "side": {parent: "top"},
		"a": {parent: "mid"}, "b": {parent: "mid"}, "c": {parent: "mid"}})
	all := p.head["mid"]
	p.change("mid", func(r *member) { r.children = []string{"b"} })
	short := p.head["mid"]
	p.change("mid", func(r *member) { r.children = children })
	r, err := p.trial("top", func(r *member) { r.pins["mid"] = short })
	if got := said(t, r, err); !slices.Equal(got, []string{fewer(all, short, "a (still below), c (still below)")}) {
		t.Errorf("%q", got)
	}
	// It counts too that a repository moved to another layer below: the pinned tree has it no longer under this one.
	p.change("mid", func(r *member) { r.children = []string{"b", "c"} })
	p.change("side", func(r *member) { r.children = []string{"a"} })
	p.change("a", func(r *member) { r.parent = "side" })
	r, err = p.trial("top", func(r *member) { r.pins["mid"] = p.head["mid"] })
	if got := said(t, r, err); !slices.Contains(got, fewer(all, p.head["mid"], "a (still below)")) {
		t.Errorf("%q", got)
	}
}

func TestAPinThatMovesAndCannotBeCompared(t *testing.T) {
	const cannot = topFile + "warning: cannot tell whether the pin of mid here, "
	for name, c := range map[string]struct {
		spoil func(p *play, all, short string)
		exit  int
		want  string
	}{
		// What cannot be read is an error already, and a list that is wrong a problem. Of an old one that is wrong, the
		// warning in TestAnApprovedListThatIsWrong says that what left it is not seen.
		"the new commit cannot be read": {func(p *play, _, short string) { p.fails[short] = true }, 2, hub + "mid: it cannot be read"},
		"the old one cannot be read":    {func(p *play, all, _ string) { p.fails[all] = true }, 2, hub + "mid: it cannot be read"},
		"the new list is wrong":         {func(p *play, _, short string) { p.at[short][gitmodules] = "[submodule\n" }, 1, hub + "mid: .gitmodules: "},
	} {
		p := linked3(t)
		all := p.head["mid"]
		p.change("mid", none)
		short := p.head["mid"]
		p.change("mid", func(r *member) { r.children, r.more = []string{"leaf"}, texts{"standards/m.md": "x"} })
		c.spoil(p, all, short)
		p.now["top"].pins["mid"] = short
		r, err := p.check("top")
		if (err != nil) != (c.exit == 2) || r == nil {
			t.Fatalf("%s: result %v, error %v", name, r, err)
		}
		got := noted(r.Problems)
		if !slices.ContainsFunc(got, func(s string) bool {
			return strings.HasPrefix(s, cannot+short+", lists all that the default branch pins at "+all+": "+c.want)
		}) || slices.ContainsFunc(r.Problems, func(p Problem) bool { return !p.Warning }) != (c.exit == 1) || strings.Contains(strings.Join(got, "\n"), "also lists") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestAPinThatIsNew(t *testing.T) {
	p := newPlay(t, true, map[string]*member{"top": {}, "mid": {parent: "top"}})
	p.change("mid", func(r *member) { r.more = texts{"standards/m.md": "x"} })
	first := ""
	for commit := range p.at { // the older one of mid
		if commit[:20] == p.of("mid") && commit != p.head["mid"] {
			first = commit
		}
	}
	p.fails[first] = true
	r, err := p.trial("top", func(r *member) { r.children, r.pins["mid"] = []string{"mid"}, first })
	if err == nil || len(r.Problems) != 0 {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
}

func TestTheTimeOfAPinThatMoves(t *testing.T) {
	p := linked3(t)
	old := p.head["mid"]
	p.change("mid", func(r *member) { r.more = texts{"standards/m.md": "x"} })
	o := options(p.tree, checkout(t, hub+"top", p.files(p.now["top"])))
	pin(t, o.Dir, "mid", p.head["mid"])
	o.Children = true
	o.Source = readsWith(func(ctx context.Context, a schema.Address, commit string) (Level, error) {
		if commit == old {
			<-ctx.Done()
			return Level{}, ctx.Err()
		}
		return p.Read(ctx, a, commit)
	})
	c := newResolver(o)
	c.walkLimit = 2 * time.Second
	r, err := c.run(t.Context(), o)
	if err == nil || err.Error() != "cannot check the tree below top: the rest, after 2s" || len(r.Problems) != 0 {
		t.Errorf("error %v, %q", err, noted(r.Problems))
	}
}
