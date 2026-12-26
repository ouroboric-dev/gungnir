package layers

import (
	"context"
	"fmt"
	"slices"

	"github.com/ouroboric-dev/gungnir/schema"
)

// approval is one entry of a list in the approved tree: the children that the checked repository still lists, at the
// commits that its default branch pins, and all that those commits list, at the commits that they pin.
type approval struct {
	by     child  // the layer; the zero value for the checked repository
	at     string // its commit
	pinner string // the name of the layer that pins that commit
	listed child
}

// approvals finds the approved tree of the last one of a chain. unsure says that a part of it could not be read. loose
// are the repositories in it with no commit, so that nobody can say what they listed.
func (c *resolver) approvals(ctx context.Context, line []*node, r *report) (all []approval, loose map[string]bool, unsure bool) {
	own := line[len(line)-1]
	above := map[string]bool{}
	for _, n := range line {
		above[key(n.level.Addr)] = true
	}
	loose = map[string]bool{}
	fail := func(what string) {
		unsure = true
		r.cannot(what)
	}
	late := func() bool { // a read may have ended early too
		if ctx.Err() != nil {
			fail(c.notAll(line, c.late()))
		}
		return ctx.Err() != nil
	}
	if late() {
		return nil, loose, unsure
	}
	pinned := map[string][]string{} // by the default branch, by the key of the repository
	if slices.ContainsFunc(own.children, func(l child) bool { return len(l.modules) > 0 }) {
		// Its hierarchy.yaml does not matter here: one that is invalid there could not be mended otherwise.
		level, err := c.source.Read(ctx, own.level.Addr, "")
		if err == nil {
			level.Addr = own.level.Addr
			var children []child
			if children, _, err = c.children(ctx, level, &schema.Hierarchy{}); err == nil {
				for _, l := range children {
					pinned[l.key] = pinsOf(l, level.Pins)
				}
			}
		}
		if late() {
			return nil, loose, unsure
		}
		if err != nil {
			fail("cannot check what the default branch pins: " + cutAt(err.Error(), 1000))
			return nil, loose, unsure
		}
	}
	type step struct {
		listed         child
		commit, pinner string
	}
	var next []step
	seen := map[string]bool{}
	add := func(a approval, commits []string, pinner string) {
		listed := a.listed
		if above[listed.key] {
			return
		}
		all = append(all, a)
		if _, ok := loose[listed.key]; !ok || len(commits) > 0 {
			loose[listed.key] = len(commits) == 0
		}
		for _, commit := range commits {
			if k := listed.key + "@" + commit; !seen[k] {
				seen[k] = true
				next = append(next, step{listed, commit, pinner})
			}
		}
	}
	for _, l := range own.children {
		add(approval{listed: l}, pinned[l.key], own.level.Name)
		if len(l.modules) > 0 { // a new one has no commit there yet
			loose[l.key] = false
		}
	}
	hosts := hostsOf(own)
	for count := 0; len(next) > 0; next = next[1:] {
		s := next[0]
		if !hosts[hostOf(s.listed.addr)] { // which is a problem already, or it is gone
			continue
		}
		if count++; count > mostRepositories {
			fail(c.notAll(line, "the rest, after 1,000 pinned commits"))
			break
		}
		n := c.commit(ctx, s.listed, s.commit)
		if late() {
			break
		}
		if n.err != nil {
			fail("cannot check " + cutAt(n.err.Error(), 1000) + pinnedAt(s.commit, s.pinner))
			continue
		}
		for _, l := range n.children {
			add(approval{s.listed, s.commit, s.pinner, l}, pinsOf(l, n.level.Pins), c.nameOf(s.listed))
		}
	}
	return all, loose, unsure
}

// commit reads the lists of a repository at a commit, or gives those that were read before.
func (c *resolver) commit(ctx context.Context, listed child, commit string) *node {
	if n := c.known[listed.key]; n != nil && n.err == nil && n.level.At == commit {
		return n
	}
	if n := c.commits[listed.key+"@"+commit]; n != nil {
		return n
	}
	return c.remember(c.read(ctx, listed.addr, commit), commit)
}

// remember keeps the lists of a repository at a commit.
func (c *resolver) remember(n *node, commit string) *node {
	n = &node{level: Level{Addr: n.level.Addr, Pins: n.level.Pins}, children: n.children, err: n.err}
	if n.err == nil {
		n.err = c.keepLists(n)
	}
	if n.err != nil {
		n.children, n.level.Pins = nil, nil
	}
	c.commits[key(n.level.Addr)+"@"+commit] = n
	return n
}

func pinsOf(l child, pins map[string]string) []string {
	var all []string
	for _, m := range l.modules {
		if commit := pins[m.path]; commit != "" {
			all = append(all, commit)
		}
	}
	return all
}

func pinnedAt(commit, by string) string { return fmt.Sprintf(" (at %s, which %s pins)", commit, by) }

func (c *resolver) nameOf(l child) string {
	if n := c.known[l.key]; n != nil {
		return n.level.Name
	}
	return l.name
}

// checkGone compares the approved tree with the tree of now, for a repository that left the list of a lower layer. That
// layer cannot choose what it is compared with: only a pull request in the checked repository moves its pins, and those
// of its default branch count. partly says that not all of the tree of now is known.
func (c *resolver) checkGone(ctx context.Context, line, tree []*node, partly bool, r *report) {
	ctx, cancel := context.WithDeadline(ctx, c.walkEnd)
	defer cancel()
	own := line[len(line)-1]
	approved, loose, unsure := c.approvals(ctx, line, r)
	now := map[string]bool{}
	for _, n := range append([]*node{own}, tree...) {
		partly = partly || n.err != nil || n.holes.count > 0
		for _, l := range n.children {
			now[l.key] = true
		}
	}
	say := func(warning bool, format string, args ...any) {
		r.add(Problem{Level: own.level.Name, Where: schema.HierarchyFile, Message: cutAt(fmt.Sprintf(format, args...), 10_000), Warning: warning})
	}
	left, known, lists := map[string]bool{}, map[string]bool{}, map[string][]child{}
	for _, a := range approved {
		known[a.listed.key] = true
		lists[a.by.key] = append(lists[a.by.key], a.listed)
	}
	for _, a := range own.hierarchy.Left {
		k := key(a)
		left[k] = true
		if name := c.nameOf(child{name: a.Name(), key: k}); now[k] {
			say(false, "left: %s is still below %s", name, own.level.Name)
		} else if !known[k] && !unsure {
			say(true, "left: %s is in no list that the default branch of %s pins; the entry can go", name, own.level.Name)
		}
	}
	gone := func(k string) bool { return k != "" && !now[k] }
	told := map[string]bool{}
	for _, a := range approved {
		if told[a.listed.key] || gone(a.by.key) || !gone(a.listed.key) || left[a.listed.key] { // what is below one that is gone goes with it
			continue
		}
		told[a.listed.key] = true
		seen := map[string]bool{a.listed.key: true}
		var below few
		for next := lists[a.listed.key]; len(next) > 0; next = next[1:] {
			if k := next[0].key; gone(k) && !seen[k] && !left[k] {
				seen[k] = true
				below.add(cut(c.nameOf(next[0])))
				next = append(next, lists[k]...)
			}
		}
		what := fmt.Sprintf("%s is gone: %s listed it at %s, which %s pins, and lists it no longer", cut(c.nameOf(a.listed)), cut(c.nameOf(a.by)), a.at, cut(a.pinner))
		switch {
		case partly:
			r.cannot("cannot tell whether " + what)
			continue
		case below.count == 1:
			what += "; below it was " + below.String()
		case below.count > 1:
			what += "; below it were " + below.String()
		}
		say(false, "%s", what)
	}
	if unsure {
		return
	}
	seen := map[string]bool{}
	for next := slices.Clone(own.children); len(next) > 0; next = next[1:] {
		l := next[0]
		if seen[l.key] {
			continue
		}
		seen[l.key] = true
		if !known[l.key] {
			say(true, "%s is below %s, and in no list that the default branch of %s pins yet", cut(c.nameOf(l)), own.level.Name, own.level.Name)
		}
		n := c.known[l.key]
		if n == nil || n.err != nil || len(n.children) == 0 {
			continue
		}
		if loose[l.key] {
			say(true, "%s has no pinned commit; a repository that leaves its list is not reported", cut(n.level.Name))
		} else {
			next = append(next, n.children...)
		}
	}
}
