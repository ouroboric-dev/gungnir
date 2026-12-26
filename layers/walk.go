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
	holes     few       // why children may lack some
	hook      hook      // with Children, of the checked repository and those below it
	err       error     // it could not be read, and the rest is empty
}

// findHoles finds why children may lack a repository: a problem of the .gitmodules, or a file or folder that stands in
// the place of a file with a list, or only looks like one.
func (n *node) findHoles() {
	for _, p := range append(slices.Clone(n.bad), checkOdd([]Level{n.level})...) {
		name := sameName(p.Where)
		if name == gitmodules || name == misplaced || name == schema.HierarchyFile || isBelow(schema.HierarchyFile, name) {
			n.holes.add(fmt.Sprintf("%s: %s: %s", cmp.Or(n.level.Addr.String(), n.level.Name), p.Where, p.Message))
		}
	}
}

// node reads a repository at its head, or gives the one that was read before. Those of the chain are there from the start,
// so that the checked repository is always that of the working tree. Of any other one the files are not kept, but for what
// the checks of the tree below need.
func (c *resolver) node(ctx context.Context, listed child) *node {
	if n := c.known[listed.key]; n != nil {
		return n
	}
	n := c.read(ctx, listed.addr, "")
	if n.err == nil && c.below {
		n.err = c.keep(n)
	}
	if n.err != nil || !c.below {
		n.level.Files, n.level.Odd, n.level.parsed, n.bad = nil, nil, nil, nil
	}
	c.known[listed.key] = n
	return n
}

// ruleSize is about what a rule or a finding takes besides its title or message.
const ruleSize = 200

// keep leaves of a repository what a check of it, or of one below it, needs: the data, and the rules and the hook in the
// place of the text that holds them. One may be found again under another layer, so it does not end with its own check.
func (c *resolver) keep(n *node) error {
	rules, findings := parseRules(n.level)
	for i := range rules { // a part of the text would keep all of it
		r := &rules[i]
		r.ID, r.Word, r.Title = strings.Clone(r.ID), strings.Clone(r.Word), strings.Clone(r.Title)
		for t := range r.Tightens {
			r.Tightens[t] = strings.Clone(r.Tightens[t])
		}
		c.kept += ruleSize + len(r.Title)
	}
	for i := range findings {
		f := &findings[i]
		f.Message, f.prefix = strings.Clone(f.Message), strings.Clone(f.prefix)
		c.kept += ruleSize + len(f.Message)
	}
	n.level.parsed = &parsed{rules, findings}
	n.hook = readHook(n.level)
	for _, text := range append(slices.Clone(n.hook.wrong), n.hook.parents...) {
		c.kept += len(text)
	}
	files := Files{}
	for _, path := range n.level.Files.inStandards(yamlExtension) {
		files[path] = n.level.Files[path]
		c.kept += len(files[path])
	}
	n.level.Files = files
	return c.keepLists(n)
}

// keepLists counts what a repository lists, and why that may not be all.
func (c *resolver) keepLists(n *node) error {
	for _, text := range n.holes.first {
		c.kept += len(text)
	}
	for _, l := range n.children {
		c.kept += ruleSize + len(l.addr.String())
		for _, m := range l.modules {
			c.kept += len(m.name) + len(m.path)
		}
	}
	if c.kept > c.mostKept {
		return fmt.Errorf("%s: the data of the tree is larger than %d MiB", n.level.Addr, c.mostKept>>20)
	}
	return nil
}

// read reads a repository at a commit, or at its head.
func (c *resolver) read(ctx context.Context, a schema.Address, commit string) *node {
	n := &node{}
	n.level, n.err = c.fetch(ctx, a, commit)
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
	return n
}

// mostRepositories is how many repositories one walk comes to, with those that could not be read.
const mostRepositories = 1000

// walk goes through the tree below the last layer of a chain, the nearest repositories first. It shows visit each entry
// of a list with the layer that lists it, and later each repository once: n when it was read, or closed, which says why
// it was not asked for. The layers of the chain are not below it, whoever lists them. It ends when visit says false. At a
// limit it ends too, and rest names what it did not come to.
//
// It reaches the hosts that the layer opens and no other, so that no repository further down chooses one. Below the checked
// repository it is that one which opens them, for a walk from a layer there too.
func (c *resolver) walk(ctx context.Context, chain []*node, visit func(by *node, listed child, n *node, closed string) bool) (rest string) {
	if c.walkEnd.IsZero() {
		c.walkEnd = time.Now().Add(c.walkLimit)
	}
	c.openAhead(ctx)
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
	opens := chain[min(len(chain)-1, c.checked)]
	hosts := hostsOf(opens)
	for ; len(next) > 0; next = next[1:] {
		for _, s := range next { // the ones that come next
			if len(chain) <= c.checked { // the walk may end before it comes to them
				break
			}
			if s.listed.addr != (schema.Address{}) && hosts[hostOf(s.listed.addr)] && c.known[s.listed.key] == nil && !c.start(s.listed.addr, "") {
				break
			}
		}
		by, listed := next[0].by, next[0].listed
		var n *node
		closed := ""
		if host := hostOf(listed.addr); listed.addr == (schema.Address{}) {
			closed = fmt.Sprintf("%s: its address is relative to that of %s, which is not known", listed.name, by.level.Name)
		} else if !hosts[host] {
			closed = fmt.Sprintf(`%s: its host %s is not open to a check from %s: add "- %s" to hosts: in %s of %s`,
				listed.addr, host, opens.level.Name, host, schema.HierarchyFile, opens.level.Name)
		} else {
			n = c.node(limited, listed)
		}
		if ctx.Err() != nil {
			return rest
		}
		if limited.Err() != nil {
			return c.late()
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

// answer is what lookBelow found for a layer.
type answer struct {
	found  map[string]bool
	twice  map[string]string
	unread few
}

// lookBelow finds names among the repositories below the layers of a chain. A name that a layer lists counts, also when
// that repository cannot be read. With the tree below, the checked repository and those below it look at the whole of
// their tree, to tell of a name that two have.
func (c *resolver) lookBelow(ctx context.Context, chain []*node) below {
	return func(holder int, names []string) (map[string]bool, map[string]string, few) {
		var id strings.Builder // a layer is asked again for each repository below it
		for _, n := range chain[:holder+1] {
			fmt.Fprintf(&id, "%p ", n)
		}
		if a, ok := c.asked[id.String()]; ok {
			return a.found, a.twice, a.unread
		}
		whole := c.below && holder >= c.checked
		twice, by := map[string]string{}, map[string]schema.Address{}
		found, missing := map[string]bool{}, map[string]bool{}
		for _, name := range names {
			missing[name] = true
		}
		var unread few
		unread.addAll(chain[holder].holes)
		rest := c.walk(ctx, chain[:holder+1], func(_ *node, listed child, n *node, closed string) bool {
			switch {
			case closed != "":
				unread.add(closed)
			case n == nil:
				found[listed.name] = true
				delete(missing, listed.name)
				if first, ok := by[listed.name]; !ok {
					by[listed.name] = listed.addr
				} else if whole && twice[listed.name] == "" && !same(first, listed.addr) {
					twice[listed.name] = fmt.Sprintf("%s and %s", first, listed.addr)
				}
			case n.err != nil:
				unread.add(n.err.Error())
			default:
				unread.addAll(n.holes)
			}
			return whole || len(missing) > 0
		})
		if rest != "" {
			rest := few{[]string{rest}, 1}
			rest.addAll(unread)
			unread = rest
		}
		if n := chain[holder]; c.known[key(n.level.Addr)] == n { // one at a pin does not stay, and its place in memory may be used again
			c.asked[id.String()] = answer{found, twice, unread}
		}
		return found, twice, unread
	}
}
