package layers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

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

// approvedTree is that of a repository, as far as it is known.
type approvedTree struct {
	all    []approval
	unsure bool                // a part of it could not be read, which is an error already
	loose  map[string]bool     // the repositories in it with no commit, so that nobody can say what they listed
	gaps   []string            // the lists in it that are wrong or lack a commit; one of today may mend them, so they are no error
	holes  bool                // a list is wrong, so that all may lack some
	told   map[string]bool     // those of loose that a gap names
	pinned map[string][]string // the commits that the default branch pins, by the key of the repository
}

// approvals finds the approved tree of the last one of a chain.
func (c *resolver) approvals(ctx context.Context, line []*node, r *report) approvedTree {
	own := line[len(line)-1]
	tree := approvedTree{loose: map[string]bool{}, told: map[string]bool{}}
	loose := tree.loose
	// A list that the check cannot read in full, and a submodule with no commit, are named: what left one is not seen.
	wrong := func(n *node, whose string) {
		if n.holes.count > 0 {
			tree.holes = true
			tree.gaps = append(tree.gaps, fmt.Sprintf("not all that %s is known (%s)", whose, n.holes))
		}
	}
	type gap struct{ key, what string }
	var lacking []gap
	lacks := func(l child, commits []string, whose, at string) {
		if len(l.modules) > 0 && len(commits) == 0 {
			lacking = append(lacking, gap{l.key, fmt.Sprintf("%s lists %s with no commit%s", whose, cut(c.nameOf(l)), at)})
		}
	}
	above := map[string]bool{}
	for _, n := range line {
		above[key(n.level.Addr)] = true
	}
	fail := func(what string) {
		tree.unsure = true
		r.cannot(what)
	}
	late := func() bool { // a read may have ended early too
		if ctx.Err() != nil {
			fail(c.notAll(line, c.late()))
		}
		return ctx.Err() != nil
	}
	if late() {
		return tree
	}
	pinned := map[string][]string{}
	tree.pinned = pinned
	defaultBranch := "the default branch of " + cut(own.level.Name)
	if len(own.children) > 0 { // one that is no submodule now may be one there
		// Its hierarchy.yaml holds no commit, so it does not matter here: one that is invalid there could not be mended otherwise.
		level, err := c.fetch(ctx, own.level.Addr, "")
		if err == nil {
			level.Name, level.Addr = own.level.Name, own.level.Addr
			level.Odd = slices.DeleteFunc(slices.Clone(level.Odd), func(o Odd) bool { return sameName(o.Path) != gitmodules })
			n := &node{level: level}
			if n.children, n.bad, err = c.children(ctx, level, &schema.Hierarchy{}); err == nil {
				for _, l := range n.children {
					pinned[l.key] = pinsOf(l, level.Pins)
					lacks(l, pinned[l.key], defaultBranch, "")
				}
				n.findHoles()
			} else if errors.Is(err, errTooMany) { // a pull request that mends it has to pass
				n.holes.add(err.Error())
				err = nil
			}
			wrong(n, defaultBranch+" lists")
		}
		if late() {
			return tree
		}
		if err != nil {
			fail("cannot check what the default branch pins: " + cutAt(err.Error(), 1000))
			return tree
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
		tree.all = append(tree.all, a)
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
		if _, there := pinned[l.key]; len(l.modules) > 0 && !there { // a new one has no commit there yet
			loose[l.key] = false
		}
	}
	hosts := hostsOf(own)
	for count := 0; len(next) > 0; next = next[1:] {
		for _, s := range next { // the ones that come next
			if hosts[hostOf(s.listed.addr)] && c.readBefore(s.listed, s.commit) == nil && !c.start(s.listed.addr, s.commit) {
				break
			}
		}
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
		name, at := c.nameOf(s.listed), fmt.Sprintf(" at %s, which %s pins", s.commit, cut(s.pinner))
		wrong(n, cut(name)+" lists"+at+",")
		for _, l := range n.children {
			commits := pinsOf(l, n.level.Pins)
			lacks(l, commits, cut(name), at)
			add(approval{s.listed, s.commit, s.pinner, l}, commits, name)
		}
	}
	for _, g := range lacking {
		if loose[g.key] && !tree.told[g.key] { // no other list has a commit of it
			tree.told[g.key] = true
			tree.gaps = append(tree.gaps, g.what)
		}
	}
	return tree
}

// commit reads the lists of a repository at a commit, or gives those that were read before.
func (c *resolver) commit(ctx context.Context, listed child, commit string) *node {
	if n := c.readBefore(listed, commit); n != nil {
		return n
	}
	return c.remember(c.read(ctx, listed.addr, commit), commit)
}

func (c *resolver) readBefore(listed child, commit string) *node {
	if n := c.known[listed.key]; n != nil && n.err == nil && n.level.At == commit {
		return n
	}
	return c.commits[listed.key+"@"+commit]
}

// remember keeps the lists of a repository at a commit.
func (c *resolver) remember(n *node, commit string) *node {
	n = &node{level: Level{Addr: n.level.Addr, Pins: n.level.Pins}, children: n.children, holes: n.holes, err: n.err}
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
	approved := c.approvals(ctx, line, r)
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
	for _, gap := range approved.gaps {
		say(true, "%s; a repository that left its list is not reported", gap)
	}
	left, known, lists := map[string]bool{}, map[string]bool{}, map[string][]child{}
	for _, a := range approved.all {
		known[a.listed.key] = true
		lists[a.by.key] = append(lists[a.by.key], a.listed)
	}
	for _, a := range own.hierarchy.Left {
		k := key(a)
		left[k] = true
		if name := c.nameOf(child{name: a.Name(), key: k}); now[k] {
			say(false, "left: %s is still below %s", name, own.level.Name)
		} else if !known[k] && !approved.unsure && !approved.holes {
			say(true, "left: %s is in no list that the default branch of %s pins; the entry can go", name, own.level.Name)
		}
	}
	gone := func(k string) bool { return k != "" && !now[k] }
	told := map[string]bool{}
	for _, a := range approved.all {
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
		say(false, `%s; when that is right, add the line "- %s" to left:`, what, asChild(a.listed.addr))
	}
	for _, l := range own.children {
		for _, warning := range c.shorter(ctx, l, approved.pinned[l.key], func(k string) bool { return left[k] || told[k] }, now) {
			say(true, "%s", warning)
		}
	}
	if approved.unsure {
		return
	}
	seen := map[string]bool{}
	for next := slices.Clone(own.children); len(next) > 0; next = next[1:] {
		l := next[0]
		if seen[l.key] {
			continue
		}
		seen[l.key] = true
		if !known[l.key] && !approved.holes {
			say(true, "%s is below %s, and in no list that the default branch of %s pins yet", cut(c.nameOf(l)), own.level.Name, own.level.Name)
		}
		n := c.known[l.key]
		if n == nil || n.err != nil || len(n.children) == 0 {
			continue
		}
		if approved.told[l.key] { // it is named already
			continue
		} else if approved.loose[l.key] {
			say(true, "%s has no pinned commit; a repository that leaves its list is not reported", cut(n.level.Name))
		} else {
			next = append(next, n.children...)
		}
	}
}

// shorter compares the commits of a submodule in the index with those that the default branch pins, for a repository that
// only the latter list. The index may be the older one, as on a branch that is behind, so it does not say which way a pin
// moves. The repository may still be below, as when a pin goes back, so it is a warning. known are the repositories that
// something is said of already, and below those of the tree of now.
func (c *resolver) shorter(ctx context.Context, l child, usual []string, known func(key string) bool, below map[string]bool) []string {
	usual = slices.Compact(slices.Sorted(slices.Values(usual))) // it may be at two paths
	var here []string
	lists := map[string]bool{}
	for _, m := range l.modules {
		for _, commit := range c.pins[m.path] {
			if !slices.Contains(here, commit) {
				here = append(here, commit)
			}
		}
	}
	if len(usual) == 0 || !slices.ContainsFunc(here, func(commit string) bool { return !slices.Contains(usual, commit) }) { // a new one, a gap or no change
		return nil
	}
	for _, commit := range here { // what another pin of it lists is not lost
		for _, entry := range c.commit(ctx, l, commit).children {
			lists[entry.key] = true
		}
	}
	var lost few
	var by []string
	unread := ""
	for _, commit := range usual {
		n := c.commit(ctx, l, commit)
		if n.err != nil { // of one that is wrong, a gap says that nothing is seen
			unread = cmp.Or(unread, n.err.Error())
		}
		for _, entry := range n.children {
			if lists[entry.key] || known(entry.key) {
				continue
			}
			lists[entry.key] = true
			what := cut(c.nameOf(entry))
			if below[entry.key] {
				what += " (still below)"
			}
			lost.add(what)
			if !slices.Contains(by, commit) {
				by = append(by, commit)
			}
		}
	}
	if ctx.Err() != nil { // which is an error already
		return nil
	}
	var all []string
	name := cut(c.nameOf(l))
	for _, commit := range here {
		if slices.Contains(usual, commit) {
			continue
		}
		n := c.commit(ctx, l, commit)
		doubt := n.holes.String()
		if n.err != nil {
			doubt = n.err.Error()
		}
		if doubt == "" && lost.count > 0 {
			all = append(all, fmt.Sprintf("the pin of %s here is %s; the default branch pins %s, which also lists %s", name, commit, strings.Join(by, " and "), lost))
		}
		if doubt = cmp.Or(doubt, unread); doubt != "" {
			all = append(all, fmt.Sprintf("cannot tell whether the pin of %s here, %s, lists all that the default branch pins at %s: %s", name, commit, strings.Join(usual, " and "), doubt))
		}
	}
	return all
}
