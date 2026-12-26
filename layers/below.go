package layers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// mostChains is how many chains below one layer are checked. Layers that list the same repositories multiply them.
const mostChains = 1000

// report gathers what the checks of many chains find, each thing once: a chain is checked for what its last repository
// brings, and says again what the ones above it hold.
type report struct {
	found   []Problem // without the end that a window gives
	ends    []string  // of each of these
	unsure  []string
	said    map[Problem]int // the place in found
	doubted map[string]bool // the same for unsure
}

// window is what an entry in joining makes of the problems of a repository and of all below it.
type window struct {
	soft bool   // they are warnings
	ends string // each message has this at its end
}

func (r *report) add(problems ...Problem) { r.addIn(window{}, problems...) }

// addIn adds what is found in a window. A repository may be found again outside of it, and then counts as one there.
func (r *report) addIn(w window, problems ...Problem) {
	for _, p := range problems {
		warning := p.Warning || w.soft
		p.Warning = false
		n, ok := r.said[p]
		if !ok {
			r.said[p] = len(r.found)
			p.Warning = warning
			r.found, r.ends = append(r.found, p), append(r.ends, w.ends)
			continue
		}
		r.found[n].Warning = r.found[n].Warning && warning
		if w.ends == "" {
			r.ends[n] = ""
		}
	}
}

func (r *report) has(p Problem) bool {
	p.Warning = false
	_, ok := r.said[p]
	return ok
}

func (r *report) problems() []Problem {
	all := slices.Clone(r.found)
	for n := range all {
		all[n].Message += r.ends[n]
	}
	return all
}

func (r *report) addAll(w window, f findings) {
	r.addIn(w, f.problems...)
	for _, what := range f.unsure {
		r.cannot(what)
	}
}

// err is what could not be checked, one line for each, or nil.
func (r *report) err() error {
	if len(r.unsure) == 0 {
		return nil
	}
	return errors.New(strings.Join(r.unsure, "\n"))
}

func (r *report) cannot(what string) {
	if what = onOneLine(what); !r.doubted[what] {
		r.doubted[what] = true
		r.unsure = append(r.unsure, what)
	}
}

// closedChild is a repository that is not asked for, with the layer that lists it.
type closedChild struct {
	by     *node
	listed child
	why    string
}

// readBelow reads the tree below the last one of a chain, and names its repositories apart. partly says
// that it may lack some.
func (c *resolver) readBelow(ctx context.Context, chain []*node, r *report) (tree []*node, closed []closedChild, partly bool) {
	rest := c.walk(ctx, chain, func(by *node, listed child, n *node, why string) bool {
		if why != "" {
			closed = append(closed, closedChild{by, listed, cutAt(why, 1000)})
		} else if n != nil {
			tree = append(tree, n)
		}
		return true
	})
	if rest != "" {
		r.cannot(c.notAll(chain, rest))
	}
	all := append(slices.Clone(chain), tree...)
	levels := make([]Level, len(all))
	for i, n := range all {
		levels[i] = n.level
	}
	nameApart(levels)
	for i, n := range all {
		n.level.Name = levels[i].Name
	}
	return tree, closed, rest != "" || len(closed) > 0
}

// notAll is the error for a tree that was not checked to its end.
func (c *resolver) notAll(line []*node, rest string) string {
	return fmt.Sprintf("cannot check the tree below %s: %s", line[c.checked].level.Name, rest)
}

func (c *resolver) late() string { return fmt.Sprintf("the rest, after %s", c.walkLimit) }

// shown are the levels without the files, of which not all are there.
func shown(nodes []*node) []Level {
	levels := levelsOf(nodes)
	for i := range levels {
		levels[i].Files, levels[i].Odd, levels[i].Pins, levels[i].parsed = nil, nil, nil, nil
	}
	return levels
}

// checkBelow checks each repository of the tree below the last one of a chain, under every chain by which it is found,
// and returns those that could be read.
func (c *resolver) checkBelow(ctx context.Context, chain, tree []*node, closed []closedChild, now time.Time, r *report) []*node {
	limited, cancel := context.WithDeadline(ctx, c.walkEnd)
	defer cancel()
	isClosed := map[string]bool{}
	for _, x := range closed {
		isClosed[x.listed.key] = true
		r.add(Problem{Level: x.by.level.Name, Where: x.listed.where, Message: x.why})
	}
	for _, n := range tree {
		if n.err != nil {
			r.cannot("cannot check " + cutAt(n.err.Error(), 1000))
		}
	}
	type listing struct {
		by *node
		in window
	}
	first := map[string]listing{} // by which each repository was found first, but for one in joining
	seen := map[string]bool{}
	var below []*node
	chains, ended := 0, false
	var under func(line []*node, in window)
	under = func(line []*node, in window) {
		by := line[len(line)-1]
		joining, wrong := c.entries(by, now)
		r.addIn(in, wrong...)
		for i, listed := range by.children {
			if ended || ctx.Err() != nil {
				return
			}
			if len(line) == len(chain) {
				c.startPins(line, by.children[i:])
			}
			n := c.known[listed.key]
			name := listed.name
			if n != nil {
				name = n.level.Name
			}
			say := func(in window, format string, args ...any) {
				r.addIn(in, Problem{Level: by.level.Name, Where: listed.where, Message: cutAt(fmt.Sprintf(format, args...), 1000)})
			}
			if n == by {
				say(in, "lists itself")
				continue
			}
			if n != nil && slices.Contains(line, n) {
				say(in, "lists %s, which is above it", name)
				continue
			}
			if listed.key == "" || isClosed[listed.key] {
				continue
			}
			until, isJoining := joining[listed.key]
			if isJoining && n != nil && n.err == nil && linked(by, n) {
				isJoining = false
				r.addIn(in, joiningProblem(by, "%s names %s already; take the entry out, and move the pointer when it is a submodule", name, by.level.Name))
			}
			if before, ok := first[listed.key]; isJoining {
			} else if !ok {
				first[listed.key] = listing{by, in}
			} else {
				if before.by != by {
					say(window{in.soft || before.in.soft, cmp.Or(in.ends, before.in.ends)}, "%s is listed twice, by %s and by %s", name, before.by.level.Name, by.level.Name)
				}
				if before.in.soft && !in.soft { // a third one is no better for it
					first[listed.key] = listing{by, in}
				}
			}
			if n == nil || n.err != nil {
				continue
			}
			if len(line) == mostLevels {
				r.cannot(c.notAll(line, fmt.Sprintf("a chain of more than %d repositories", mostLevels)))
				continue
			}
			if chains++; chains > mostChains {
				ended = true
				r.cannot(c.notAll(line, "the rest, after 1,000 chains"))
				return
			}
			if limited.Err() != nil {
				ended = true
				r.cannot(c.notAll(line, c.late()))
				return
			}
			if !seen[listed.key] {
				seen[listed.key] = true
				below = append(below, n)
			}
			longer := append(slices.Clone(line), n)
			inner, link := in, checkLink(by, n)
			if isJoining && len(line) == len(chain) {
				inner.soft = true
				p := joiningProblem(by, "%s is not bound by %s until it names it; last day %s", name, by.level.Name, until)
				p.Warning = true
				r.add(p)
			} else if isJoining { // the layer above did not agree to it, so nothing is softened
				inner.ends = cmp.Or(in.ends, fmt.Sprintf(" (joining: %s lists %s until %s)", cut(by.level.Name), cut(name), until))
				link[0].Message = fmt.Sprintf("%s is joining: %s lists it until %s, and it does not name %s yet", cut(name), cut(by.level.Name), until, cut(by.level.Name))
				r.addIn(in, link...)
				link = nil
			}
			r.addIn(inner, link...)
			r.addIn(inner, checkHook(chain[len(chain)-1], by, n)...)
			r.addAll(inner, c.check(ctx, longer, now))
			if len(line) == len(chain) {
				c.checkPins(limited, line, n, listed, now, inner, r)
			}
			under(longer, inner)
		}
	}
	if len(chain[len(chain)-1].children) > 0 {
		c.start(chain[len(chain)-1].level.Addr, "") // for checkGone, which comes last
	}
	under(chain, window{})
	if limited.Err() != nil && !ended { // a walk or a read of the last check may have ended early
		r.cannot(c.notAll(chain, c.late()))
	}
	return below
}

func linked(by, n *node) bool {
	return n.hierarchy.Parent != nil && same(*n.hierarchy.Parent, by.level.Addr)
}

// checkLink checks that a repository names the layer that lists it.
func checkLink(by, n *node) []Problem {
	if linked(by, n) {
		return nil
	}
	names := "no parent"
	if p := n.hierarchy.Parent; p != nil {
		names = p.String()
	}
	return []Problem{{Level: n.level.Name, Where: schema.HierarchyFile, Message: fmt.Sprintf("its hierarchy.yaml names %s; %s lists it", cutAt(names, 1000), by.level.Name)}}
}

// checkPins checks a submodule of the checked repository, the last one of the line, at the commits of the index too. in is
// the window of its head.
func (c *resolver) checkPins(ctx context.Context, line []*node, head *node, listed child, now time.Time, in window, r *report) {
	by := line[len(line)-1]
	for _, m := range listed.modules {
		if len(c.pins[m.path]) == 0 {
			r.add(Problem{Level: by.level.Name, Where: gitmodules, Message: fmt.Sprintf(`submodule "%s": has no commit in the index`, cut(m.name))})
		}
		for _, commit := range c.pins[m.path] {
			if commit == head.level.At {
				continue
			}
			if ctx.Err() != nil {
				r.cannot(c.notAll(line, c.late()))
			} else {
				c.checkPin(ctx, line, head, listed, commit, now, in, r)
			}
		}
	}
}

// startPins reads the commits of the index ahead for the children that checkPins comes to next.
func (c *resolver) startPins(line []*node, next []child) {
	for _, listed := range next {
		n := c.known[listed.key]
		if n == nil || n.err != nil || slices.Contains(line, n) {
			continue
		}
		for _, m := range listed.modules {
			for _, commit := range c.pins[m.path] {
				if commit != n.level.At && !c.start(listed.addr, commit) {
					return
				}
			}
		}
	}
}

func (c *resolver) checkPin(ctx context.Context, line []*node, head *node, listed child, commit string, now time.Time, in window, r *report) {
	at := pinnedAt(commit, line[len(line)-1].level.Name)
	n := c.read(ctx, listed.addr, commit)
	c.remember(n, commit)
	if ctx.Err() != nil { // which is no fault of the repository
		r.cannot(c.notAll(line, c.late()))
		return
	}
	if n.err != nil {
		r.cannot("cannot check " + cutAt(n.err.Error(), 1000) + at)
		return
	}
	n.level.Name = head.level.Name
	if linked(line[len(line)-1], n) {
		in = window{} // this commit is bound
	}
	f := c.check(ctx, append(slices.Clone(line), n), now)
	f.problems = append(checkLink(line[len(line)-1], n), f.problems...)
	for i, p := range f.problems {
		if p.Level == n.level.Name && !r.has(p) { // what the head has too is said already
			f.problems[i].Message += at
		}
	}
	for i, what := range f.unsure {
		if !r.doubted[onOneLine(what)] {
			f.unsure[i] += at
		}
	}
	r.addAll(in, f)
}

// readPins reads the commit of each submodule of the checked repository from the index: that of GIT_INDEX_FILE, when a
// hook has set it. Where that one may belong to another repository, the commits of the repository's own index count too.
func (c *resolver) readPins(ctx context.Context, top string, checked *node) error {
	c.pins = map[string][]string{}
	var patterns []string
	for _, listed := range checked.children {
		for _, m := range listed.modules {
			patterns = append(patterns, exactly(m.path))
		}
	}
	if len(patterns) == 0 { // with none, git lists everything
		return nil
	}
	indexes, err := c.git.tracked(ctx, top, patterns...)
	for _, index := range indexes {
		for entry := range strings.SplitSeq(index.text, "\x00") {
			about, path, _ := strings.Cut(entry, "\t")
			if f := strings.Fields(about); len(f) == 3 && f[0] == "160000" && f[2] == "0" && !slices.Contains(c.pins[path], f[1]) {
				c.pins[path] = append(c.pins[path], f[1])
			}
		}
	}
	return err
}
