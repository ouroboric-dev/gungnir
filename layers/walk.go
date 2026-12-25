package layers

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// node is a repository of the tree, as it was read once.
type node struct {
	level     Level
	hierarchy *schema.Hierarchy
	children  []child
	bad       []Problem // of its .gitmodules, so that children may lack some
	err       error     // it could not be read, and the rest is empty
}

// node reads a repository at its head, or gives the one that was read before. Those of the chain are there from the start,
// so that the checked repository is always that of the working tree.
func (c *resolver) node(ctx context.Context, a schema.Address) *node {
	if n := slices.IndexFunc(c.known, func(n *node) bool { return same(n.level.Addr, a) }); n >= 0 {
		return c.known[n]
	}
	n := &node{}
	n.level, n.err = c.source.Read(ctx, a, "")
	n.level.Name, n.level.Addr = a.Name(), a
	if n.err == nil {
		n.hierarchy, n.err = hierarchyOf(n.level, a.String())
	}
	if n.err == nil {
		n.children, n.bad, n.err = c.children(ctx, n.level, n.hierarchy)
	}
	c.known = append(c.known, n)
	return n
}

// walk goes through the tree below a layer, the nearest repositories first. It shows visit each entry of a list with the
// layer that lists it, and later each repository once: n when it was read, or closed, which says why it was not asked for.
// It ends when visit says false.
//
// It reaches the hosts that the layer opens and no other, so that no repository further down chooses one.
func (c *resolver) walk(ctx context.Context, from *node, visit func(by *node, listed child, n *node, closed string) bool) {
	type step struct {
		by     *node
		listed child
	}
	seen := []schema.Address{from.level.Addr}
	var next []step
	list := func(by *node) bool {
		for _, listed := range by.children {
			if !visit(by, listed, nil, "") {
				return false
			}
			next = append(next, step{by, listed})
		}
		return true
	}
	if !list(from) {
		return
	}
	hosts := hostsOf(from)
	for ; len(next) > 0; next = next[1:] {
		by, listed := next[0].by, next[0].listed
		if slices.ContainsFunc(seen, func(a schema.Address) bool { return same(a, listed.addr) }) {
			continue
		}
		seen = append(seen, listed.addr)
		var n *node
		closed := ""
		if host := hostOf(listed.addr); listed.addr == (schema.Address{}) {
			closed = fmt.Sprintf("%s: its address is relative to that of %s, which is not known", listed.name, by.level.Name)
		} else if !hosts[host] {
			closed = fmt.Sprintf(`%s: its host %s is not open to a check from %s: add "- %s" to hosts: in %s of %s`,
				listed.addr, host, from.level.Name, host, schema.HierarchyFile, from.level.Name)
		} else {
			n = c.node(ctx, listed.addr)
		}
		if !visit(by, listed, n, closed) || ctx.Err() != nil || n != nil && !list(n) {
			return
		}
	}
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
		found := map[string]bool{}
		var unread []string
		holes := func(n *node) {
			for _, p := range n.bad {
				unread = append(unread, fmt.Sprintf("%s: %s: %s", cmp.Or(n.level.Addr.String(), n.level.Name), p.Where, p.Message))
			}
		}
		holes(chain[holder])
		c.walk(ctx, chain[holder], func(_ *node, listed child, n *node, closed string) bool {
			switch {
			case closed != "":
				unread = append(unread, closed)
			case n == nil:
				found[listed.name] = true
			case n.err != nil:
				unread = append(unread, n.err.Error())
			default:
				holes(n)
			}
			return slices.ContainsFunc(names, func(name string) bool { return !found[name] })
		})
		return found, unread
	}
}
