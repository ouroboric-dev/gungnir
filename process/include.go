package process

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// frame is one graph part as it is expanded: the part, the prefix its node ids take (spec §3.6), and the graphs
// that include it.
type frame struct {
	g      *part
	prefix string          // "" for the top graph and for an include with no id; else the include ids, joined by --
	chain  []string        // the refs of the graphs from the top graph to g, outermost first
	via    string          // how g is included, for a refusal: ", included as X by graph Y, ..."; "" for the top
	own    map[string]bool // the ids of g's own nodes (inline nodes, step and loop uses), bodies included
	outer  *frame          // the graph that includes g; nil for the top graph
	taken  map[string]bool // the roles of g that a step took its choice from
}

// choice is what the nearest graph that speaks of the role chose for it, from f's part outward; nil when none does.
func (f *frame) choice(role string) *schema.Chosen {
	for ; f != nil; f = f.outer {
		if c, ok := f.g.graph.Roles[role]; ok {
			f.taken[role] = true
			return &schema.Chosen{Choice: c, Graph: f.g.ref.String()}
		}
	}
	return nil
}

// choose writes the choice at a flat node of f's part and at its reviewers, once their roles are final.
func (f *frame) choose(n *schema.Node) {
	if !agentOrLoop(*n) {
		return
	}
	n.Choice = f.choice(n.Role)
	for i := range n.Reviewers {
		n.Reviewers[i].Choice = f.choice(n.Reviewers[i].Role)
	}
}

// allTaken refuses a role of f's part that no step has, once the part is expanded. A parameter may give a step another
// role in this run, so a role that a step has with the graph's own parameters is no fault.
func (x *expander) allTaken(f *frame) error {
	left := func(f *frame) []string {
		return slices.DeleteFunc(slices.Sorted(maps.Keys(f.g.graph.Roles)), func(role string) bool { return f.taken[role] })
	}
	roles := left(f)
	if len(roles) == 0 {
		return nil
	}
	alone := &frame{g: f.g, chain: f.chain, via: f.via, own: f.own, taken: maps.Clone(f.taken)}
	if _, err := x.withDefaults(alone); err != nil {
		return fmt.Errorf("with its own parameters: %w", err)
	}
	if roles = left(alone); len(roles) == 0 {
		return nil
	}
	return fmt.Errorf("roles.%s: no step has this role with the graph's own parameters: neither one of the graph itself, nor one of a graph that it includes and that says nothing of the role", roles[0])
}

func topFrame(top *part) *frame {
	return &frame{g: top, chain: []string{top.ref.String()}, own: ownIDs(top.graph.Nodes), taken: map[string]bool{}}
}

// ownIDs gives the ids of the nodes a graph part writes itself: every node but a graph's use, bodies included.
func ownIDs(nodes []schema.PartNode) map[string]bool {
	out := map[string]bool{}
	var walk func([]schema.PartNode)
	walk = func(nodes []schema.PartNode) {
		for _, n := range nodes {
			if n.Graph == "" {
				out[n.ID] = true
			}
			walk(n.Body)
		}
	}
	walk(nodes)
	return out
}

// source is where a node of the flat graph, or a reviewer's session, comes from.
type source struct {
	what   string   // the part and the use, as a refusal names them
	chain  []string // the refs of the parts from the top graph to the part that wrote it (spec §3.8)
	graphs int      // how many refs of chain are graphs
}

// from is the source of what f's part writes itself, or, with use set, of the step or loop part use, used as node
// id of f's part.
func (f *frame) from(use *part, id string) source {
	if use == nil {
		return source{what: f.g.String() + f.via, chain: slices.Clone(f.chain), graphs: len(f.chain)}
	}
	return source{
		what:   fmt.Sprintf("%s, used as node %s of %s%s", use, id, f.g, f.via),
		chain:  append(slices.Clone(f.chain), use.ref.String()),
		graphs: len(f.chain),
	}
}

// reviewer is the source of a reviewer of a loop use whose source is s, from step part st.
func (s source) reviewer(st *part) source {
	s.chain = append(slices.Clone(s.chain), st.ref.String())
	return s
}

// place records the source of a flat node, and refuses a second node of the same id, naming both sources (spec §3.6).
func (x *expander) place(id string, s source) error {
	if other, dup := x.nodes[id]; dup {
		return fmt.Errorf("two nodes resolve to the id %s: one comes from %s (%s), the other from %s (%s); give each use an id (spec §3.6)",
			id, other.what, strings.Join(other.chain, " > "), s.what, strings.Join(s.chain, " > "))
	}
	x.nodes[id] = s
	return nil
}

// inside returns the flat id a reference of field names: a node of the part that holds it. back_to, reruns,
// reviews, deviation_from, from and over stay inside their part (spec §3.4).
func (f *frame) inside(field, id string) (string, error) {
	if !f.own[id] {
		return "", fmt.Errorf("%s %s is not a node of %s: a %s stays inside the part that holds it; a part reads another part only through an include's inputs and outputs (spec §3.4)", field, id, f.g, field)
	}
	return flatID(f.prefix, id), nil
}

// hidden explains a name a node of f's part cannot read that is a node of a graph f's part includes: it is not one
// of that graph's outputs. It is "" for any other name.
func (x *expander) hidden(f *frame, name string) string {
	s, ok := x.nodes[flatID(f.prefix, name)]
	if !ok || s.graphs <= len(f.chain) || !slices.Equal(s.chain[:len(f.chain)], f.chain) {
		return ""
	}
	return fmt.Sprintf("%s is a node of graph %s, which it includes, and not one of its outputs: a graph reads only the outputs of the graphs it includes (spec §3.4)", name, s.chain[len(f.chain)])
}

// include expands a use of a graph (spec §3.4, §3.6): the included graph's nodes join the flat graph, with ids
// prefixed by the use's id when it has one. Its inputs bind at the use, as a step's do; inside, a node reads only
// its own scope, the inputs and the built-in sources. Its outputs join sc, under their ids as the including graph
// writes them (<use id>--<output id>, or the output's id when the use has no id). Its parameters take their values
// from giv, recorded under at, the use's path; their reaches, and below, the reaches of the including graph's
// parameters that go on into it, reach its nodes.
func (x *expander) include(f *frame, n schema.PartNode, ref schema.Ref, sc scope, giv map[string]given, at string, below []reach) ([]schema.Node, error) {
	who := fmt.Sprintf("%s: the use of graph %s", f.g, ref)
	if n.ID != "" {
		who += " as " + n.ID
	}
	fail := func(err error) ([]schema.Node, error) { return nil, fmt.Errorf("%s: %w", who, err) }
	if slices.Contains(f.chain, ref.String()) {
		return fail(fmt.Errorf("an include cycle: %s", strings.Join(append(slices.Clone(f.chain), ref.String()), " -> ")))
	}
	inc, err := x.part(f.g, ref, schema.LevelGraph)
	if err != nil {
		return fail(err)
	}
	gp := inc.graph
	own := ownIDs(gp.Nodes)
	for _, in := range gp.Inputs {
		if own[in] {
			return fail(fmt.Errorf("%s: input %s is also the id of one of its nodes: a node inside could not tell which it reads", inc, in))
		}
	}
	if err := bindsOnly(n, inc, gp.Inputs); err != nil {
		return fail(err)
	}
	if len(n.Unbind) > 0 {
		return fail(fmt.Errorf("bind %s: null: only a step or a loop may leave an input unbound; %s binds every input to a node", n.Unbind[0], inc))
	}
	ids, _, _, err := x.bind(f, n, gp.Inputs, sc)
	if err != nil {
		return fail(err)
	}
	inner := scope{}
	for i, name := range gp.Inputs {
		inner[name] = ids[i]
	}
	as := ""
	if n.ID != "" {
		as = " as " + n.ID
	}
	child := &frame{
		g: inc, prefix: f.prefix, chain: append(slices.Clone(f.chain), ref.String()),
		via: fmt.Sprintf(", included%s by %s%s", as, f.g, f.via), own: own,
		outer: f, taken: map[string]bool{},
	}
	if n.ID != "" {
		child.prefix = flatID(f.prefix, n.ID)
	}
	vals, err := x.values(inc, giv, at)
	if err != nil {
		return fail(err)
	}
	reaches, err := x.graphParams(child, vals)
	if err != nil {
		return fail(err)
	}
	nodes, err := x.expand(child, gp.Nodes, inner, at, append(slices.Clone(below), reaches...))
	if err != nil {
		return nil, err
	}
	for _, o := range gp.Outputs {
		id, ok := inner[o]
		if !ok || slices.Contains(gp.Inputs, o) {
			return fail(fmt.Errorf("%s: output %s is not a node of its own scope: an output names a node of the graph outside any body", inc, o))
		}
		sc[flatID(n.ID, o)] = id
	}
	if err := x.allTaken(child); err != nil {
		return fail(fmt.Errorf("%s: %w", inc, err))
	}
	x.designInput = x.designInput || gp.DesignInput
	return nodes, nil
}
