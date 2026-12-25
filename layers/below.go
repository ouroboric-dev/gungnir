package layers

import (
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
	problems []Problem
	unsure   []string
	said     map[Problem]bool
	doubted  map[string]bool // the same for unsure
}

func (r *report) add(problems ...Problem) {
	for _, p := range problems {
		if !r.has(p) {
			r.problems = append(r.problems, p)
			p.Warning = false
			r.said[p] = true
		}
	}
}

func (r *report) has(p Problem) bool {
	p.Warning = false
	return r.said[p]
}

func (r *report) addAll(f findings) {
	r.add(f.problems...)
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

// readBelow reads the tree below the last one of a chain, and names its repositories apart.
func (c *resolver) readBelow(ctx context.Context, chain []*node, r *report) (tree []*node, closed []closedChild) {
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
	return tree, closed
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
		levels[i].Files, levels[i].Odd, levels[i].parsed = nil, nil, nil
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
	first := map[string]*node{} // the layer by which each repository was found first
	var below []*node
	chains, ended := 0, false
	var under func(line []*node)
	under = func(line []*node) {
		by := line[len(line)-1]
		for _, listed := range by.children {
			if ended || ctx.Err() != nil {
				return
			}
			n := c.known[listed.key]
			name := listed.name
			if n != nil {
				name = n.level.Name
			}
			say := func(format string, args ...any) {
				r.add(Problem{Level: by.level.Name, Where: listed.where, Message: cutAt(fmt.Sprintf(format, args...), 1000)})
			}
			if n == by {
				say("lists itself")
				continue
			}
			if n != nil && slices.Contains(line, n) {
				say("lists %s, which is above it", name)
				continue
			}
			if listed.key == "" || isClosed[listed.key] {
				continue
			}
			before := first[listed.key]
			if before == nil {
				first[listed.key] = by
			} else if before != by {
				say("%s is listed twice, by %s and by %s", name, before.level.Name, by.level.Name)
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
			if before == nil {
				below = append(below, n)
			}
			longer := append(slices.Clone(line), n)
			r.add(checkLink(by, n)...)
			r.add(checkHook(chain[len(chain)-1], by, n)...)
			r.addAll(c.check(ctx, longer, now))
			if len(line) == len(chain) {
				c.checkPins(limited, line, n, listed, now, r)
			}
			under(longer)
		}
	}
	under(chain)
	if limited.Err() != nil && !ended { // a walk or a read of the last check may have ended early
		r.cannot(c.notAll(chain, c.late()))
	}
	return below
}

// checkLink checks that a repository names the layer that lists it.
func checkLink(by, n *node) []Problem {
	names := "no parent"
	if p := n.hierarchy.Parent; p != nil {
		if same(*p, by.level.Addr) {
			return nil
		}
		names = p.String()
	}
	return []Problem{{Level: n.level.Name, Where: schema.HierarchyFile, Message: fmt.Sprintf("its hierarchy.yaml names %s; %s lists it", cutAt(names, 1000), by.level.Name)}}
}

// checkPins checks a submodule of the checked repository, the last one of the line, at the commits of the index too.
func (c *resolver) checkPins(ctx context.Context, line []*node, head *node, listed child, now time.Time, r *report) {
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
				c.checkPin(ctx, line, head, listed, commit, now, r)
			}
		}
	}
}

func (c *resolver) checkPin(ctx context.Context, line []*node, head *node, listed child, commit string, now time.Time, r *report) {
	at := fmt.Sprintf(" (at %s, which %s pins)", commit, line[len(line)-1].level.Name)
	n := c.read(ctx, listed.addr, commit)
	if n.err != nil {
		r.cannot("cannot check " + cutAt(n.err.Error(), 1000) + at)
		return
	}
	n.level.Name = head.level.Name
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
	r.addAll(f)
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
