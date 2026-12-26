package layers

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// joining is the part of a hierarchy.yaml with an entry for each address, up to a day.
func joining(until string, addresses ...string) string {
	text := "joining:\n"
	for _, a := range addresses {
		text += "- {repository: '" + a + "', until: " + until + "}\n"
	}
	return text
}

func saysAll(t *testing.T, r *Result, want ...string) {
	t.Helper()
	if got := noted(r.Problems); !slices.Equal(got, want) {
		t.Errorf("have\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestBadEntries(t *testing.T) {
	const own = "mid:" + up + ": joining: "
	entry := func(until, address string) *tree { // a tree in which mid lists a leaf that does not name it
		s := deepTree(t)
		s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", hub+"side") + joining(until, address)
		s.repos[hub+"leaf"][up] = parent("", hub+"under")
		s.repos[hub+"leaf"][lintConfig] = hooked("[]")
		return s
	}
	for _, c := range []struct{ until, address, want string }{
		{"2026-12-24", hub + "leaf", "leaf: 2026-12-24 is over"},
		{"2027-01-25", hub + "leaf", "leaf: 2027-01-25 is more than 30 days ahead"},
		{"2026-12-31", hub + "x", hub + "x is no child of mid"},
		{"2026-12-31", hub + "under", hub + "under is no child of mid"},
		{"2026-12-24", hub + "x", hub + "x is no child of mid"},
	} {
		s := entry(c.until, c.address)
		// It is found without a look at the child, and it has no effect.
		saysAll(t, resolved(t, s.from("mid")), own+c.want)
		saysAll(t, resolved(t, s.below("mid")), own+c.want, "leaf:"+up+": its hierarchy.yaml names no parent; mid lists it",
			"leaf:.pre-commit-config.yaml: check-layers: args do not hold --parent org/mid")
		// The check of a child does not look at it.
		s.repos[hub+"leaf"][up] = parent(hub + "mid")
		expect(t, resolved(t, s.from("leaf")).Problems)
	}
	for _, until := range []string{"2026-12-25", "2027-01-24"} {
		expect(t, resolved(t, entry(until, "ssh://git@github.com:22/org/leaf").from("mid")).Problems)
	}
}

// theWindow is top > mid > leaf > under, in which mid lists the leaf up to a day, and the leaf and under break five things.
func theWindow(t *testing.T, until string) *tree {
	const list = "standards/hvergelmir/pins.yaml"
	s := deepTree(t)
	s.repos[hub+"top"]["standards/"+baseline] = "images: {min_age_days: 7}\n"
	s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", hub+"side") + joining(until, hub+"leaf")
	s.repos[hub+"mid"][list], s.repos[hub+"side"][list] = "a: [1]\n", "a: [1]\n"
	s.repos[hub+"leaf"] = texts{up: parent("", hub+"under"), lintConfig: "no file", list: "a: [1]\n",
		"standards/" + baseline: "images: {min_age_days: 1}\n", "standards/l.md": "## MM-01 (MUST) x\n"}
	s.repos[hub+"under"][list] = "a: [2]\n"
	s.repos[hub+"lowest"][list] = "a: [1, 2]\n"
	return s
}

func TestTheWindow(t *testing.T) {
	five := []string{
		"leaf:" + up + ": %sits hierarchy.yaml names no parent; mid lists it",
		"leaf:.pre-commit-config.yaml: %sno .pre-commit-config.yaml, so no check-layers hook; add it with args: [--parent, org/mid]",
		"leaf:standards/l.md:1: %sduplicate rule ID MM-01 (also in mid:standards/b.md:1)",
		"leaf:standards/" + baseline + ": %simages.min_age_days: 1 loosens 7 (top)",
		"under:standards/hvergelmir/pins.yaml: %sa: drops 1 from mid",
	}
	with := func(kind, end string) []string {
		var all []string
		for _, text := range five {
			all = append(all, strings.Replace(text, "%s", kind, 1)+end)
		}
		return all
	}
	for _, day := range []string{"2026-12-25", "2027-01-24"} {
		s := theWindow(t, day)
		own := "mid:" + up + ": warning: joining: leaf is not bound by mid until it names it; last day " + day
		saysAll(t, resolved(t, s.below("mid")), append([]string{own}, with("warning: ", "")...)...)
		saysAll(t, resolved(t, s.from("mid")))
		// The layers above see errors.
		above := with("", " (joining: mid lists leaf until "+day+")")
		above[0] = "leaf:" + up + ": leaf is joining: mid lists it until " + day + ", and it does not name mid yet"
		saysAll(t, resolved(t, s.below("top")), above...)
	}
	// With an entry that is over there is no window.
	saysAll(t, resolved(t, theWindow(t, "2026-12-24").below("mid")), append([]string{"mid:" + up + ": joining: leaf: 2026-12-24 is over"}, with("", "")...)...)
}

// lineOf is top > mid, and a leaf beside them.
func lineOf(t *testing.T, submodules bool) *play {
	return newPlay(t, submodules, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top"}, "leaf": {}})
}

func TestAddingARepository(t *testing.T) {
	bothWays(t, func(t *testing.T, submodules bool) {
		p := lineOf(t, submodules)
		p.exits(0, "top", "mid", "leaf")
		p.change("mid", func(r *member) { r.children = []string{"leaf"} })
		p.exits(1, "mid") // without the entry
		p.change("mid", func(r *member) { r.joining = []string{"leaf"} })
		p.exits(0, "mid")
		p.exits(1, "top")
		p.change("leaf", func(r *member) { r.parent = "mid" })
		p.exits(0, "leaf")
		p.exits(1, "mid", "top") // the entry is to go
		p.change("mid", func(r *member) { r.joining = nil })
		if submodules {
			p.exits(1, "mid")
			p.change("mid", func(r *member) { r.pins["leaf"] = p.head["leaf"] })
		}
		p.exits(0, "leaf", "mid", "top")
	})
}

func TestMovingARepository(t *testing.T) {
	for name, c := range map[string]struct {
		top, a, b []string // what each lists beside x
		aAbove    string
		bAbove    string
		first     string // the one that takes the last step first, or "" when either may
	}{
		"side by side": {top: []string{"a", "b"}, aAbove: "top", bAbove: "top"},
		"a above b":    {top: []string{"a"}, a: []string{"b"}, aAbove: "top", bAbove: "a", first: "b"},
		"b above a":    {top: []string{"b"}, b: []string{"a"}, aAbove: "b", bAbove: "top", first: "a"},
	} {
		t.Run(name, func(t *testing.T) {
			bothWays(t, func(t *testing.T, submodules bool) {
				for _, first := range []string{"a", "b"} {
					p := newPlay(t, submodules, map[string]*member{"top": {children: c.top}, "a": {parent: c.aAbove, children: append(slices.Clone(c.a), "x")},
						"b": {parent: c.bAbove, children: c.b}, "x": {parent: "a", children: []string{"y"}}, "y": {parent: "x"}})
					p.exits(0, "top", "a", "b", "x", "y")
					p.change("b", func(r *member) { r.children = append(slices.Clone(c.b), "x") })
					p.exits(1, "b") // without the entry
					p.change("b", func(r *member) { r.joining = []string{"x"} })
					p.exits(0, "b")
					p.change("x", func(r *member) { r.parent = "b" })
					p.exits(0, "x")
					last := map[string]func(){
						"a": func() { p.change("a", func(r *member) { r.children = c.a }) },
						"b": func() {
							p.change("b", func(r *member) { r.joining, r.pins["x"] = nil, p.head["x"] })
						},
					}
					second := map[string]string{"a": "b", "b": "a"}[first]
					last[first]()
					if c.first == "" || c.first == first {
						p.exits(0, first)
					} else {
						p.exits(1, first)
					}
					last[second]()
					p.exits(0, "top", "a", "b", "x", "y")
				}
			})
		})
	}
}

func TestTakingARepositoryOut(t *testing.T) {
	bothWays(t, func(t *testing.T, submodules bool) {
		p := lineOf(t, submodules)
		p.change("leaf", func(r *member) { r.parent = "mid" })
		p.change("mid", func(r *member) { r.children = []string{"leaf"} })
		p.change("top", func(r *member) {
			r.more = texts{"standards/a.md": "## OU-AA-01 (MUST) x\n", "standards/" + exceptions: scopedTo("OU-AA-01", "leaf")}
		})
		p.exits(0, "top", "mid", "leaf")
		p.change("mid", func(r *member) { r.children = nil })
		p.exits(1, "mid", "top") // while a record names it
		p.change("mid", func(r *member) { r.children = []string{"leaf"} })
		p.change("top", func(r *member) { delete(r.more, "standards/"+exceptions) })
		p.exits(0, "top", "mid", "leaf")
		p.change("mid", func(r *member) { r.children = nil })
		p.exits(0, "mid")
		p.exits(1, "leaf")
		p.change("leaf", func(r *member) { r.parent = "" })
		p.exits(0, "leaf", "mid")
	})
}

func TestAReleaseStaysRedAbove(t *testing.T) {
	bothWays(t, func(t *testing.T, submodules bool) {
		p := lineOf(t, submodules)
		p.change("leaf", func(r *member) { r.parent = "mid" })
		p.change("mid", func(r *member) { r.children = []string{"leaf"} })
		p.exits(0, "top", "mid", "leaf")
		p.change("leaf", func(r *member) { r.parent = "" })
		p.exits(0, "leaf")
		p.exits(1, "mid", "top")
		p.change("mid", func(r *member) { r.joining = []string{"leaf"} }) // to 2026-12-31
		for _, day := range []string{"2026-12-25", "2026-12-26", "2026-12-30", "2026-12-31"} {
			p.day = day
			p.exits(0, "mid")
			p.exits(1, "top")
		}
		p.day = "2027-01-01"
		p.exits(1, "mid", "top")
		p.until = "2027-01-31"
		p.change("mid", func(*member) {})
		p.exits(0, "mid")
		p.exits(1, "top")
	})
}

func TestTwoAtOnce(t *testing.T) {
	bothWays(t, func(t *testing.T, submodules bool) {
		p := newPlay(t, submodules, map[string]*member{"top": {children: []string{"mid"}}, "mid": {parent: "top"}, "one": {}, "two": {}})
		p.change("mid", func(r *member) { r.children, r.joining = []string{"one", "two"}, []string{"one", "two"} })
		p.exits(0, "mid")
		p.change("one", func(r *member) { r.parent = "mid" })
		p.change("two", func(r *member) { r.parent = "mid" })
		p.exits(1, "mid")
		p.change("mid", func(r *member) { r.joining, r.pins = []string{"two"}, map[string]string{} })
		p.exits(1, "mid")
		p.change("mid", func(r *member) { r.joining = nil })
		p.exits(0, "mid", "top", "one", "two")
	})
}

func TestEntriesFromAbove(t *testing.T) {
	const own = "mid:" + up + ": joining: "
	s := theWindow(t, "2026-12-31")
	for entry, want := range map[string]string{
		joining("2026-12-24", hub+"leaf"):   "leaf: 2026-12-24 is over",
		joining("2027-01-25", hub+"leaf"):   "leaf: 2027-01-25 is more than 30 days ahead",
		joining("2026-12-31", hub+"nobody"): hub + "nobody is no child of mid",
	} {
		s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", hub+"side") + entry
		r := resolved(t, s.below("top"))
		if got := noted(r.Problems); len(got) != 6 || got[0] != own+want || strings.Contains(strings.Join(got, ""), "(joining") {
			t.Errorf("%s: %q", want, got)
		}
	}
	// One at a commit that the top pins, and no longer at the head, is none.
	p := newPlay(t, true, map[string]*member{"top": {}, "mid": {parent: "top", children: []string{"leaf"}, joining: []string{"leaf"}}, "leaf": {parent: "mid"}})
	p.change("top", func(r *member) { r.children = []string{"mid"} })
	p.exits(1, "top")
	p.change("mid", func(r *member) { r.joining = nil })
	p.exits(0, "top")

	// Entries in the window of another one: the first layer that is not bound counts for all that is below it.
	s = theWindow(t, "2026-12-31")
	s.repos[hub+"leaf"][up] = parent("", hub+"under") + joining("2026-12-24", hub+"under") // which is bound
	s.repos[hub+"under"][up] = parent("", hub+"lowest") + joining("2026-12-30", hub+"lowest")
	s.repos[hub+"under"][gitmodules] = ""
	s.repos[hub+"lowest"][up], s.repos[hub+"lowest"]["standards/x.md"] = parent(""), "## MM-01 (MUST) x\n"
	const end = " (joining: mid lists leaf until 2026-12-31)"
	for name, has := range map[string][]string{
		"mid": {"leaf:" + up + ": warning: joining: under: 2026-12-24 is over", "under:" + up + ": warning: its hierarchy.yaml names no parent; leaf lists it",
			"lowest:" + up + ": warning: lowest is joining: under lists it until 2026-12-30, and it does not name under yet", "lowest:standards/x.md:1: warning: duplicate rule ID MM-01 (also in mid:standards/b.md:1) (joining: under lists lowest until 2026-12-30)"},
		"top": {"leaf:" + up + ": joining: under: 2026-12-24 is over" + end, "under:" + up + ": its hierarchy.yaml names no parent; leaf lists it" + end,
			"lowest:" + up + ": lowest is joining: under lists it until 2026-12-30, and it does not name under yet" + end, "lowest:standards/x.md:1: duplicate rule ID MM-01 (also in mid:standards/b.md:1)" + end},
	} {
		got := noted(resolved(t, s.below(name)).Problems)
		for _, want := range has {
			if !slices.Contains(got, want) {
				t.Errorf("from %s: %q\nlacks %s", name, got, want)
			}
		}
		if name == "mid" && slices.ContainsFunc(got, func(text string) bool { return !strings.Contains(text, ": warning: ") }) {
			t.Errorf("not all are warnings: %q", got)
		}
	}
}

func TestAJoinedChildIsChecked(t *testing.T) {
	s := theWindow(t, "2026-12-31")
	s.repos[hub+"leaf"] = texts{up: parent(hub+"mid", hub+"under"), "standards/" + baseline: "images: {min_age_days: 1}\n", "standards/hvergelmir/pins.yaml": "a: [1]\n"}
	s.repos[hub+"under"]["standards/hvergelmir/pins.yaml"] = "a: [1, 2]\n"
	for _, name := range []string{"mid", "top"} {
		saysAll(t, resolved(t, s.below(name)), "mid:"+up+": joining: leaf names mid already; take the entry out, and move the pointer when it is a submodule", "leaf:standards/"+baseline+": images.min_age_days: 1 loosens 7 (top)")
	}
}

// What cannot be checked is no warning in a window.
func TestWhatAWindowLeaves(t *testing.T) {
	s := theWindow(t, "2026-12-31")
	s.repos[hub+"under"][up] = "version: 2\n"
	s.repos[hub+"leaf"][up] = parent("", hub+"under", hub+"nobody", "https://evil.example/x")
	r, err := Resolve(t.Context(), s.below("mid"))
	if err == nil || !strings.Contains(err.Error(), "cannot check "+hub+"under: ") || !strings.Contains(err.Error(), "cannot check "+hub+"nobody: ") || strings.Count(err.Error(), "\n") != 1 {
		t.Errorf("error %v", err)
	}
	hard := slices.DeleteFunc(noted(r.Problems), func(text string) bool { return strings.Contains(text, ": warning: ") })
	if len(hard) != 1 || !strings.HasPrefix(hard[0], "leaf:"+up+": https://evil.example/x: its host evil.example is not open") {
		t.Errorf("problems %q", hard)
	}
	// A list that leads up or to the repository itself is for the child to mend.
	s = theWindow(t, "2026-12-31")
	s.repos[hub+"leaf"][up] = parent("", hub+"mid", hub+"leaf")
	got := noted(resolved(t, s.below("mid")).Problems)
	for _, want := range []string{"lists itself", "lists mid, which is above it"} {
		if !slices.Contains(got, "leaf:"+up+": warning: "+want) {
			t.Errorf("%q lacks %s", got, want)
		}
	}
	// Nor is the child itself, when it is on such a host or cannot be read.
	for _, address := range []string{hub + "nobody", "https://evil.example/x"} {
		s = deepTree(t)
		s.repos[hub+"leaf"][up] = parent(hub+"mid", address) + joining("2026-12-31", address)
		r, err = Resolve(t.Context(), s.below("mid"))
		if (err == nil) == (len(r.Problems) == 0 || r.Problems[0].Warning) {
			t.Errorf("%s: %q, error %v", address, noted(r.Problems), err)
		}
	}
}

// A repository may be found in a window and outside of it, whichever comes first.
func TestAWindowThatIsNotTheOnlyWay(t *testing.T) {
	for _, order := range [][]string{{"leaf", "side"}, {"side", "leaf"}} {
		// mid lists leaf and side. The leaf is joining, and both list under, which names side and has a wrong heading.
		s := deepTree(t)
		s.repos[hub+"mid"][up] = parent(hub+"top", hub+order[0], hub+order[1]) + joining("2026-12-31", hub+"leaf")
		s.repos[hub+"leaf"][up] = parent("", hub+"under")
		s.repos[hub+"side"][up] = parent(hub+"mid", hub+"under")
		s.repos[hub+"under"] = texts{up: parent(hub + "side"), "standards/u.md": "## MM-01 (MUST) x\n"}
		for name, twice := range map[string]string{"mid": ": warning: under is listed twice, by ", "top": ": under is listed twice, by "} {
			r := resolved(t, s.below(name))
			got := noted(r.Problems)
			if below := strings.Split(names(r.Below), " > "); len(below) != map[string]int{"mid": 3, "top": 4}[name] {
				t.Errorf("%s: below %s", name, below)
			}
			if !slices.Contains(got, "under:standards/u.md:1: duplicate rule ID MM-01 (also in mid:standards/b.md:1)") {
				t.Errorf("%s, %q: %q", name, order, got)
			}
			if !slices.ContainsFunc(got, func(text string) bool {
				return strings.Contains(text, twice+order[0]+" and by "+order[1]+map[string]string{"top": " (joining: mid lists leaf until 2026-12-31)"}[name])
			}) {
				t.Errorf("%s, %q: not twice in %q", name, order, got)
			}
		}
	}
	// With a third layer, two that are bound list it.
	s := deepTree(t)
	s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", hub+"side", hub+"third") + joining("2026-12-31", hub+"leaf")
	s.repos[hub+"leaf"][up] = parent("", hub+"under")
	s.repos[hub+"side"][up], s.repos[hub+"third"] = parent(hub+"mid", hub+"under"), texts{up: parent(hub+"mid", hub+"under")}
	s.repos[hub+"under"] = texts{up: parent(hub + "side")}
	if got := noted(resolved(t, s.below("mid")).Problems); !slices.Contains(got, "third:"+up+": under is listed twice, by side and by third") {
		t.Errorf("%q", got)
	}
}

// threeLists is mid with three children that each list under; those named are joining.
func threeLists(t *testing.T, joins ...string) *tree {
	s := deepTree(t)
	s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", hub+"side", hub+"third")
	for i, name := range joins {
		joins[i] = hub + name
	}
	if len(joins) > 0 {
		s.repos[hub+"mid"][up] += joining("2026-12-31", joins...)
	}
	for _, name := range []string{"leaf", "side", "third"} {
		above := hub + "mid"
		if slices.Contains(joins, hub+name) {
			above = ""
		}
		s.repos[hub+name] = texts{up: parent(above, hub+"under")}
	}
	s.repos[hub+"under"] = texts{up: parent(hub + "leaf")}
	return s
}

func TestWhichListCountsAsTheFirst(t *testing.T) {
	twice := func(kind, a, b string) string {
		return b + ":" + up + ": " + kind + "under is listed twice, by " + a + " and by " + b
	}
	for _, c := range []struct{ joins, want []string }{
		{nil, []string{twice("", "leaf", "side"), twice("", "leaf", "third")}},
		{[]string{"leaf"}, []string{twice("warning: ", "leaf", "side"), twice("", "side", "third")}},
		{[]string{"leaf", "side"}, []string{twice("warning: ", "leaf", "side"), twice("warning: ", "leaf", "third")}},
	} {
		got := noted(resolved(t, threeLists(t, slices.Clone(c.joins)...).below("mid")).Problems)
		got = slices.DeleteFunc(got, func(text string) bool { return !strings.Contains(text, "listed twice") })
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %q", c.joins, got)
		}
	}
	// A layer that is found in the window first and then outside of it: its list is one of a bound layer then.
	s := deepTree(t)
	s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", hub+"side", hub+"third") + joining("2026-12-31", hub+"leaf")
	s.repos[hub+"leaf"][up] = parent("", hub+"under")
	s.repos[hub+"side"][up] = parent(hub+"mid", hub+"under")
	s.repos[hub+"under"] = texts{up: parent(hub+"side", hub+"lowest")}
	s.repos[hub+"lowest"] = texts{up: parent(hub + "under")}
	s.repos[hub+"third"] = texts{up: parent(hub+"mid", hub+"lowest")}
	if got := noted(resolved(t, s.below("mid")).Problems); !slices.Contains(got, "third:"+up+": lowest is listed twice, by under and by third") || strings.Contains(strings.Join(got, ""), "by under and by under") {
		t.Errorf("%q", got)
	}
}

func TestTheDayOfAnEntry(t *testing.T) {
	// The day is that of UTC, whatever the zone of the clock.
	east, west := time.FixedZone("", 3*3600), time.FixedZone("", -3*3600)
	for _, c := range []struct {
		now         time.Time
		until, want string
	}{
		{time.Date(2026, 12, 26, 1, 0, 0, 0, east), "2026-12-25", ""},
		{time.Date(2026, 12, 26, 1, 0, 0, 0, east), "2027-01-25", "leaf: 2027-01-25 is more than 30 days ahead"},
		{time.Date(2026, 12, 24, 23, 0, 0, 0, west), "2026-12-24", "leaf: 2026-12-24 is over"},
		{time.Date(2026, 12, 24, 23, 0, 0, 0, west), "2027-01-24", ""},
	} {
		s := deepTree(t)
		s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf") + joining(c.until, hub+"leaf")
		o := s.from("mid")
		o.Now = c.now
		var want []string
		if c.want != "" {
			want = []string{"mid:" + up + ": joining: " + c.want}
		}
		saysAll(t, resolved(t, o), want...)
	}
}

func TestEntriesOfOneName(t *testing.T) {
	const other = "https://github.com/two/leaf"
	s := deepTree(t)
	s.repos[hub+"leaf"][up] = parent(hub + "mid")
	s.repos[other] = texts{up: parent(""), lintConfig: hooked("[--parent, org/mid]")}
	for until, want := range map[string]string{
		"2026-12-31": "warning: joining: github.com/two/leaf is not bound by mid until it names it; last day 2026-12-31",
		"2026-12-24": "joining: github.com/two/leaf: 2026-12-24 is over",
	} {
		s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", other) + joining(until, other)
		if got := noted(resolved(t, s.below("mid")).Problems); len(got) != 2 || got[0] != "mid:"+up+": "+want || !strings.HasPrefix(got[1], "github.com/two/leaf:") {
			t.Errorf("%q", got)
		}
	}
	s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf", other) + joining("2026-12-31", other)
	if got := noted(resolved(t, s.below("top")).Problems); !slices.Equal(got, []string{"github.com/two/leaf:" + up + ": github.com/two/leaf is joining: mid lists it until 2026-12-31, and it does not name mid yet"}) {
		t.Errorf("%q", got)
	}
}

func TestAnEntryThatIsDoneInsideAWindow(t *testing.T) {
	s := theWindow(t, "2026-12-31")
	s.repos[hub+"leaf"][up] = parent("", hub+"under") + joining("2026-12-30", hub+"under") // which names leaf
	const done = "joining: under names leaf already; take the entry out, and move the pointer when it is a submodule"
	for name, want := range map[string]string{"mid": "warning: " + done, "top": done + " (joining: mid lists leaf until 2026-12-31)"} {
		if got := noted(resolved(t, s.below(name)).Problems); !slices.Contains(got, "leaf:"+up+": "+want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestAHeadingOfTheLayerInAWindow(t *testing.T) {
	// It counts as a rule only since the child has rules with its prefix.
	s := deepTree(t)
	s.repos[hub+"mid"]["standards/b.md"] = "## qq-07 of the queue\n"
	const wrong = `rule heading does not parse: "## qq-07 of the queue"`
	for _, joins := range []bool{true, false} {
		s.repos[hub+"leaf"] = texts{up: parent(hub + "mid"), "standards/l.md": "## QQ-01 (MUST) x\n"}
		s.repos[hub+"mid"][up] = parent(hub+"top", hub+"leaf")
		kind := ""
		if joins {
			s.repos[hub+"leaf"][up], kind = parent(""), "warning: "
			s.repos[hub+"mid"][up] += joining("2026-12-31", hub+"leaf")
		}
		got := noted(resolved(t, s.below("mid")).Problems)
		if !slices.ContainsFunc(got, func(text string) bool { return strings.HasPrefix(text, "mid:standards/b.md:1: "+kind+wrong) }) {
			t.Errorf("%q", got)
		}
	}
}

func TestLongNamesInAWindow(t *testing.T) {
	long := func(c string) string { return strings.Repeat(c, 3000) }
	address := func(c string) string { return hub + long(c) }
	from := func(until, child string) *tree {
		return &tree{t: t, repos: map[string]map[string]string{
			hub + "top":  {up: parent("", address("m"))},
			address("m"): {up: parent(hub+"top", address("l")) + joining(until, child)},
			address("l"): {up: parent(""), "standards/x.md": "## x-1 (MUST) x\n"},
		}}
	}
	for _, c := range []struct{ until, child string }{{"2026-12-31", address("l")}, {"2026-12-24", address("l")}, {"2026-12-31", address("x")}} {
		r := resolved(t, from(c.until, c.child).below("top"))
		if !strings.Contains(strings.Join(noted(r.Problems), ""), "joining: ") {
			t.Error("no such problem")
		}
		for _, p := range r.Problems {
			if before, end, joins := strings.Cut(p.Message, "joining"); joins && (len(end) > 1100 || strings.HasPrefix(before, "l") && len(before) > 200) {
				t.Errorf("%d bytes: %.300s", len(p.Message), p.Message)
			}
		}
	}
}

func TestThePinInAWindow(t *testing.T) {
	bound, free := strings.Repeat("a", 40), strings.Repeat("b", 40)
	s := deepTree(t)
	s.repos[hub+"mid"][up] = parent(hub+"top") + joining("2026-12-31", hub+"leaf")
	s.repos[hub+"mid"][gitmodules] = submodule("l", "l", "../leaf")
	s.repos[hub+"leaf"] = texts{up: parent(""), lintConfig: "no file", "standards/l.md": "## MM-01 (MUST) x\n"}
	const rule = "duplicate rule ID MM-01 (also in mid:standards/b.md:1)"
	s.at = map[string]map[string]string{free: {up: parent(""), "standards/l.md": "x\n\n## MM-01 (MUST) x\n"}, bound: {up: parent(hub + "mid"), "standards/l.md": "## MM-01 (MUST) x\n"}}
	head := []string{"mid:" + up + ": warning: joining: leaf is not bound by mid until it names it; last day 2026-12-31",
		"leaf:" + up + ": warning: its hierarchy.yaml names no parent; mid lists it",
		"leaf:.pre-commit-config.yaml: warning: no .pre-commit-config.yaml, so no check-layers hook; add it with args: [--parent, org/mid]",
		"leaf:standards/l.md:1: warning: " + rule}
	o := s.below("mid")
	pin(t, o.Dir, "l", free)
	saysAll(t, resolved(t, o), append(slices.Clone(head), "leaf:standards/l.md:3: warning: "+rule+" (at "+free+", which mid pins)")...)
	// A commit that names the layer is bound by it, whatever the head says.
	pin(t, o.Dir, "l", bound)
	head[3] = "leaf:standards/l.md:1: " + rule
	saysAll(t, resolved(t, o), head...)
}
