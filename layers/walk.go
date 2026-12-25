package layers

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// node is a repository of the tree, as it was read once.
type node struct {
	level     Level
	hierarchy *schema.Hierarchy
	children  []child
	bad       []Problem // of its .gitmodules
	holes     []string  // why children may lack some
	err       error     // it could not be read, and the rest is empty
}

// findHoles finds why children may lack a repository: a problem of the .gitmodules, or a file or folder that stands in
// the place of a file with a list, or only looks like one.
func (n *node) findHoles() {
	for _, p := range append(slices.Clone(n.bad), checkOdd([]Level{n.level})...) {
		name := sameName(p.Where)
		if name == gitmodules || name == misplaced || name == schema.HierarchyFile || isBelow(schema.HierarchyFile, name) {
			n.holes = append(n.holes, fmt.Sprintf("%s: %s: %s", cmp.Or(n.level.Addr.String(), n.level.Name), p.Where, p.Message))
		}
	}
}

// node reads a repository at its head, or gives the one that was read before. Those of the chain are there from the start,
// so that the checked repository is always that of the working tree. Of any other one the files are not kept.
func (c *resolver) node(ctx context.Context, listed child) *node {
	a := listed.addr
	if n := c.known[listed.key]; n != nil {
		return n
	}
	n := &node{}
	n.level, n.err = c.source.Read(ctx, a, "")
	n.level.Name, n.level.Addr = a.Name(), a
	if n.err == nil {
		n.hierarchy, n.err = hierarchyOf(n.level, a.String())
	}
	if n.err == nil {
		if n.children, n.bad, n.err = c.children(ctx, n.level, n.hierarchy); n.err != nil {
			n.err = fmt.Errorf("%s: %w", a, n.err)
		}
	}
	if n.err == nil {
		n.findHoles()
	}
	n.level.Files, n.level.Odd = nil, nil
	c.known[listed.key] = n
	return n
}

// mostRepositories is how many repositories one walk comes to, with those that could not be read.
const mostRepositories = 1000

// walk goes through the tree below the last layer of a chain, the nearest repositories first. It shows visit each entry
// of a list with the layer that lists it, and later each repository once: n when it was read, or closed, which says why
// it was not asked for. The layers of the chain are not below it, whoever lists them. It ends when visit says false. At a
// limit it ends too, and rest names what it did not come to.
//
// It reaches the hosts that the layer opens and no other, so that no repository further down chooses one.
func (c *resolver) walk(ctx context.Context, chain []*node, visit func(by *node, listed child, n *node, closed string) bool) (rest string) {
	if c.walkEnd.IsZero() {
		c.walkEnd = time.Now().Add(c.walkLimit)
	}
	limited, cancel := context.WithDeadline(ctx, c.walkEnd)
	defer cancel()
	type step struct {
		by     *node
		listed child
	}
	from := chain[len(chain)-1]
	above, seen := map[string]bool{}, map[string]bool{}
	for _, n := range chain {
		above[key(n.level.Addr)] = true
	}
	var next []step
	count := 0
	list := func(by *node) bool {
		for _, listed := range by.children {
			known := listed.key != ""
			if known && above[listed.key] {
				continue
			}
			if !visit(by, listed, nil, "") {
				return false
			}
			if known && seen[listed.key] {
				continue
			}
			if count == mostRepositories {
				rest = "the rest, after 1,000 repositories"
				continue
			}
			count++
			seen[listed.key] = true
			next = append(next, step{by, listed})
		}
		return true
	}
	if !list(from) {
		return rest
	}
	hosts := hostsOf(from)
	for ; len(next) > 0; next = next[1:] {
		by, listed := next[0].by, next[0].listed
		var n *node
		closed := ""
		if host := hostOf(listed.addr); listed.addr == (schema.Address{}) {
			closed = fmt.Sprintf("%s: its address is relative to that of %s, which is not known", listed.name, by.level.Name)
		} else if !hosts[host] {
			closed = fmt.Sprintf(`%s: its host %s is not open to a check from %s: add "- %s" to hosts: in %s of %s`,
				listed.addr, host, from.level.Name, host, schema.HierarchyFile, from.level.Name)
		} else {
			n = c.node(limited, listed)
		}
		if ctx.Err() != nil {
			return rest
		}
		if limited.Err() != nil {
			return fmt.Sprintf("the rest, after %s", c.walkLimit)
		}
		if !visit(by, listed, n, closed) || n != nil && !list(n) {
			return rest
		}
	}
	return rest
}

// hostsOf are the hosts that a walk from a layer reaches: its own, those of the repositories that it lists itself, and
// those that its hierarchy.yaml names.
func hostsOf(n *node) map[string]bool {
	hosts := map[string]bool{hostOf(n.level.Addr): true}
	for _, c := range n.children {
		hosts[hostOf(c.addr)] = true
	}
	for _, host := range n.hierarchy.Hosts {
		hosts[strings.ToLower(host)] = true
	}
	return hosts
}

// hostOf is the host of an address in small letters, with a port that is not the one of its scheme.
func hostOf(a schema.Address) string {
	_, _, host, _ := split(a)
	return strings.ToLower(host)
}

// lookBelow finds names among the repositories below the layers of a chain. A name that a layer lists counts, also when
// that repository cannot be read.
func (c *resolver) lookBelow(ctx context.Context, chain []*node) below {
	return func(holder int, names []string) (map[string]bool, []string) {
		found, missing := map[string]bool{}, map[string]bool{}
		for _, name := range names {
			missing[name] = true
		}
		unread := slices.Clone(chain[holder].holes)
		rest := c.walk(ctx, chain[:holder+1], func(_ *node, listed child, n *node, closed string) bool {
			switch {
			case closed != "":
				unread = append(unread, closed)
			case n == nil:
				found[listed.name] = true
				delete(missing, listed.name)
			case n.err != nil:
				unread = append(unread, n.err.Error())
			default:
				unread = append(unread, n.holes...)
			}
			return len(missing) > 0
		})
		if rest != "" {
			unread = append([]string{rest}, unread...)
		}
		return found, unread
	}
}
