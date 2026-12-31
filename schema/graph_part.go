package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir"
	"go.yaml.in/yaml/v3"
)

// GraphPartSchema is the schema a graph part states: a graph.yaml whose nodes may use parts (spec §3.4). A graph of
// schema 2 is a graph pack's, which ParseGraph reads.
const GraphPartSchema = 3

// GraphPart is a graph part of a process library, graphs/<name>/graph.yaml (spec §3.4). ParseGraphPart reads it; the
// resolver expands it into a flat schema-2 Graph.
type GraphPart struct {
	Name        string            `yaml:"name"`
	Version     string            `yaml:"version"`
	Schema      int               `yaml:"schema"`       // GraphPartSchema
	Serves      []string          `yaml:"serves"`       // the realms it serves: at least one, each gungnir.ValidRealm
	DesignInput bool              `yaml:"design_input"` // the run needs a design input, as a graph pack's design_input
	Inputs      []string          `yaml:"inputs"`       // the names an including graph binds at its use (an included graph only)
	Outputs     []string          `yaml:"outputs"`      // the node ids an including graph may read (an included graph only)
	Roles       map[string]Choice `yaml:"roles"`        // which agent and model a role has at this graph's own steps, and at those of a graph it includes that says nothing of the role
	Params      map[string]Param  `yaml:"params"`       // spec §3.5: each sets a path of node ids, then a field or a parameter of a use
	Nodes       []PartNode        `yaml:"nodes"`
}

// PartNode is a node of a graph part: an inline node, which is exactly a schema-2 Node of its kind and place, or a
// use of a part (Step, Loop or Graph set; spec §3.4). A body (a foreach's or a fanout's nodes) is []PartNode, so
// it may hold uses.
//
// The inline node's keys are the embedded Node's. Its nodes key decodes into Body, which shadows Node.Body: the
// embedded Node.Body stays empty. A struct with Node inlined by `yaml:",inline"` can't say that, since both would
// claim the key nodes, so UnmarshalYAML splits the keys.
type PartNode struct {
	Node

	Body []PartNode // the nodes key: a foreach's or a fanout's body

	// A use: exactly one of Step, Loop and Graph is a reference "<library>/<part>". A use writes only ID (required
	// for a step or a loop), With, Bind, and for a step Reviews and Repo, for a loop Repo.
	Step  string
	Loop  string
	Graph string
	With  map[string]any    // the used part's parameters, by name
	Bind  map[string]string // an input name of the used part: the node of this graph it reads

	// Unbind names the inputs of the used part that the use leaves unbound on purpose (bind: {name: null}); a name is
	// in Bind or in Unbind, never both (change graph spec §3.4).
	Unbind []string
}

// partNodeOwn are the keys of a PartNode that are not a Node's.
var partNodeOwn = []string{"nodes", "step", "loop", "graph", "with", "bind"}

// UnmarshalYAML decodes the keys partNodeOwn names into the PartNode's own fields, and every other key, strictly,
// into the embedded Node. Merge keys (<<) are expanded first (mergeKeys), so a merged key is split like a written one.
func (n *PartNode) UnmarshalYAML(v *yaml.Node) error {
	if v.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: a node is a mapping", v.Line)
	}
	pairs, err := mergeKeys(v)
	if err != nil {
		return err
	}
	own := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i+1 < len(pairs); i += 2 {
		to := node
		if slices.Contains(partNodeOwn, pairs[i].Value) {
			to = own
		}
		to.Content = append(to.Content, pairs[i], pairs[i+1])
	}
	var fields struct {
		Body  []PartNode         `yaml:"nodes"`
		Step  string             `yaml:"step"`
		Loop  string             `yaml:"loop"`
		Graph string             `yaml:"graph"`
		With  map[string]any     `yaml:"with"`
		Bind  map[string]*string `yaml:"bind"` // a null value leaves the name unbound
	}
	if err := own.Decode(&fields); err != nil {
		return err
	}
	// yaml.Node.Decode does not refuse unknown fields: the Node's keys go through a strict decoder, their aliases
	// resolved first, since the anchors they name may lie outside the node.
	raw, err := yaml.Marshal(unalias(node))
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&n.Node); err != nil {
		return fmt.Errorf("line %d: %w", v.Line, err)
	}
	n.Body, n.Step, n.Loop, n.Graph, n.With, n.Bind, n.Unbind = fields.Body, fields.Step, fields.Loop, fields.Graph, fields.With, nil, nil
	for _, name := range slices.Sorted(maps.Keys(fields.Bind)) {
		if to := fields.Bind[name]; to == nil {
			n.Unbind = append(n.Unbind, name)
		} else {
			if n.Bind == nil {
				n.Bind = map[string]string{}
			}
			n.Bind[name] = *to
		}
	}
	return nil
}

// mergeKeys returns the key and value pairs of a mapping with its merge keys (<<) expanded as yaml.v3 decodes them:
// a key the mapping writes wins over a merged one, a map earlier in a merged list wins over a later one, and a merged
// map's own merge keys are expanded too. The pairs are the document's nodes, so their lines stay right.
func mergeKeys(v *yaml.Node) ([]*yaml.Node, error) {
	var out, merges []*yaml.Node
	seen := map[string]bool{}
	for i := 0; i+1 < len(v.Content); i += 2 {
		k := v.Content[i]
		// As yaml.v3's isMerge: a plain <<, not a quoted one.
		if k.Kind == yaml.ScalarNode && k.Value == "<<" && (k.Tag == "" || k.Tag == "!" || k.Tag == "!!merge" || k.Tag == "tag:yaml.org,2002:merge") {
			merges = append(merges, v.Content[i+1])
			continue
		}
		seen[k.Value] = true
		out = append(out, k, v.Content[i+1])
	}
	for _, m := range merges {
		maps := []*yaml.Node{m}
		if m.Kind == yaml.SequenceNode {
			maps = m.Content
		}
		for _, e := range maps {
			if e.Kind == yaml.AliasNode {
				e = e.Alias
			}
			if e.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("line %d: a merge key (<<) merges a map, or a list of maps", m.Line)
			}
			pairs, err := mergeKeys(e)
			if err != nil {
				return nil, err
			}
			for i := 0; i+1 < len(pairs); i += 2 {
				if !seen[pairs[i].Value] {
					seen[pairs[i].Value] = true
					out = append(out, pairs[i], pairs[i+1])
				}
			}
		}
	}
	return out, nil
}

// unalias returns a copy of v with every alias replaced by a copy of what it names, and no anchors.
func unalias(v *yaml.Node) *yaml.Node {
	if v.Kind == yaml.AliasNode {
		return unalias(v.Alias)
	}
	c := *v
	c.Anchor = ""
	c.Content = make([]*yaml.Node, len(v.Content))
	for i, e := range v.Content {
		c.Content[i] = unalias(e)
	}
	return &c
}

// Use returns the level and the reference of the part the node uses, and false for an inline node. ParseGraphPart
// has checked the reference.
func (n PartNode) Use() (Level, Ref, bool) {
	lv, s := n.use()
	if lv == "" {
		return "", Ref{}, false
	}
	ref, _ := ParseRef(s)
	return lv, ref, true
}

func (n PartNode) use() (Level, string) {
	switch {
	case n.Step != "":
		return LevelStep, n.Step
	case n.Loop != "":
		return LevelLoop, n.Loop
	case n.Graph != "":
		return LevelGraph, n.Graph
	}
	return "", ""
}

// inline returns the schema-2 node an inline node writes, its body included, and false when the node, or a node of
// its body, is a use.
func (n PartNode) inline() (Node, bool) {
	if lv, _ := n.use(); lv != "" {
		return Node{}, false
	}
	out := n.Node
	if n.Body != nil {
		out.Body = make([]Node, 0, len(n.Body))
		for _, b := range n.Body {
			m, ok := b.inline()
			if !ok {
				return Node{}, false
			}
			out.Body = append(out.Body, m)
		}
	}
	return out, true
}

// useKeys are the keys a use may write, by the key that names its part (spec §3.4).
var useKeys = map[string][]string{
	"step":  {"id", "step", "with", "bind", "reviews", "repo"},
	"loop":  {"id", "loop", "with", "bind", "repo"},
	"graph": {"id", "graph", "with", "bind"},
}

// ParseGraphPart parses a graph part (spec §3.4) strictly against graph-part.schema.json, then checks what holds on
// the part alone, before any use is expanded:
//
//   - a use writes only the keys of useKeys, names one part by a valid reference, has an id unless it uses a
//     graph, and in a foreach body names no repo;
//   - every inline node passes the checks of one schema-2 node: checkNodeAlone, stageAlone (a fanout's body only
//     when it holds no use) and the outputs of an agent, a loop and its reviewers;
//   - the ids of the part's nodes and uses, bodies included, are unique, and no id, reviewer id, input, output,
//     bind name, parameter name or the part's name holds "--", which is reserved for includes (spec §3.6);
//   - serves names realms, and a model in roles has a common name;
//   - no node holds a choice, which the resolver writes;
//   - each parameter declares a valid default, and sets a path of node ids, dots between them, then a field of
//     spec §3.5's graph list, the key step, loop or graph of a use (of that kind), or a parameter name; never a
//     field of spec §3.5's never-list.
//
// What needs the parts a use names, or nodes a use adds, is the resolver's: references between nodes (input,
// reviews, reruns, back_to, from, over, deviation_from, bind's nodes, outputs), a grade's place, the types of
// inputs, the session keys against node ids, whether a parameter's path reaches a node, and a field both written
// and set, and whether a step has each role of roles. The resolver parses the flat graph back with ParseRunGraph, which runs every schema-2 check.
func ParseGraphPart(file string, data []byte) (*GraphPart, error) {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return nil, err
	}
	top, _ := doc.(map[string]any)
	name, _ := top["name"].(string)
	c := &partCheck{file: file, part: "graph " + name, seen: map[string]bool{}, keys: map[string]string{}}
	if name == "" {
		c.part = "graph part"
	}
	if s, ok := top["schema"].(json.Number); ok && s.String() != fmt.Sprint(GraphPartSchema) {
		return nil, c.fail("a graph part states schema %d, and this one states %s: a graph of schema 2 is a graph pack's", GraphPartSchema, s)
	}
	if err := refuseStrayKeys(file, data); err != nil {
		return nil, err
	}
	if err := refuseWrittenChoice(file, data); err != nil {
		return nil, err
	}
	if err := c.useKeys(top["nodes"], false); err != nil {
		return nil, err
	}
	var p GraphPart
	if err := parseYAML(file, "graph-part.schema.json", data, &p); err != nil {
		return nil, err
	}
	if strings.Contains(p.Name, "--") {
		return nil, c.reserved("the part name " + p.Name)
	}
	for _, r := range p.Serves {
		if !gungnir.ValidRealm(r) {
			return nil, c.fail("serves %q is not a realm name (lower case words joined by dashes)", r)
		}
	}
	for _, in := range p.Inputs {
		if strings.Contains(in, "--") {
			return nil, c.reserved("the input " + in)
		}
	}
	for _, out := range p.Outputs {
		if strings.Contains(out, "--") {
			return nil, c.reserved("the output " + out)
		}
	}
	if err := checkRoles(p.Roles); err != nil {
		return nil, c.fail("%v", err)
	}
	if err := c.nodes(p.Nodes); err != nil {
		return nil, err
	}
	for _, n := range sortedParamNames(p.Params) {
		if err := c.param(n, p.Params[n]); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	return &p, nil
}

// partCheck holds what ParseGraphPart learns across the part's scopes: the ids, and the reviewers' session keys.
type partCheck struct {
	file, part string
	seen       map[string]bool
	keys       map[string]string
}

func (c *partCheck) fail(format string, a ...any) error {
	return fmt.Errorf("%s: %s: %s", c.file, c.part, fmt.Sprintf(format, a...))
}

func (c *partCheck) reserved(what string) error {
	return c.fail("%s holds %q, which is reserved for includes", what, "--")
}

// useKeys checks the uses among the nodes of a decoded document before the schema runs, so that a refusal names the
// key a use may not write rather than every kind of node the use is not. body says the nodes are a foreach body.
func (c *partCheck) useKeys(nodes any, body bool) error {
	list, _ := nodes.([]any)
	for _, v := range list {
		m, _ := v.(map[string]any)
		var named []string
		for _, k := range []string{"step", "loop", "graph"} {
			if _, ok := m[k]; ok {
				named = append(named, k)
			}
		}
		if len(named) == 0 {
			kind, _ := m["kind"].(string)
			if err := c.useKeys(m["nodes"], kind == string(KindForeach)); err != nil {
				return err
			}
			continue
		}
		level := named[0]
		ref, _ := m[level].(string)
		who := fmt.Sprintf("the use of %s %s", level, ref)
		if id, ok := m["id"].(string); ok {
			who = fmt.Sprintf("node %s (a use of %s %s)", id, level, ref)
		}
		if len(named) > 1 {
			return c.fail("%s: a use names one part, by step, loop or graph; this one writes %s", who, strings.Join(named, " and "))
		}
		for _, k := range sortedKeys(m) {
			if !slices.Contains(useKeys[level], k) {
				return c.fail("%s: the key %s is not a key of a use: a use of a %s writes only %s; it cannot change what its part fixes", who, k, level, strings.Join(useKeys[level], ", "))
			}
		}
		for _, k := range []string{"with", "bind"} {
			names, ok := m[k].(map[string]any)
			if _, has := m[k]; has && !ok {
				return c.fail("%s: %s maps names to values", who, k)
			}
			for _, name := range sortedKeys(names) {
				if !partName.MatchString(name) {
					return c.fail("%s: %s: %q is not a name: it must match %s", who, k, name, partName)
				}
				if s, ok := names[name].(string); k == "bind" && names[name] != nil && (!ok || !partName.MatchString(s)) {
					return c.fail("%s: bind %s: %v is not a node id: it must match %s", who, name, names[name], partName)
				}
			}
		}
		if _, has := m["id"]; !has && level != "graph" {
			return c.fail("%s needs an id: a use of a %s has one; only a graph's use may leave it out", who, level)
		}
		if _, has := m["repo"]; has && body {
			return c.fail("%s: a node in a foreach body names no repo: the task's leaf is its repo", who)
		}
	}
	return nil
}

// nodes checks the nodes of one scope of the part, and the bodies inside it.
func (c *partCheck) nodes(nodes []PartNode) error {
	for _, n := range nodes {
		if n.ID != "" {
			if strings.Contains(n.ID, "--") {
				return c.reserved("the node id " + n.ID)
			}
			if c.seen[n.ID] {
				return c.fail("node id %q is used twice", n.ID)
			}
			c.seen[n.ID] = true
		}
		if lv, ref := n.use(); lv != "" {
			if _, err := ParseRef(ref); err != nil {
				return c.fail("node %s: %v", n.ID, err)
			}
			for _, name := range append(sortedKeys(n.Bind), n.Unbind...) {
				if strings.Contains(name, "--") {
					return c.reserved(fmt.Sprintf("node %s: the bind name %s", n.ID, name))
				}
			}
			continue
		}
		for _, r := range n.Reviewers {
			if strings.Contains(r.ID, "--") {
				return c.reserved(fmt.Sprintf("node %s: the reviewer id %s", n.ID, r.ID))
			}
		}
		// The checks of one schema-2 node run on a copy, whose defaults stay out of the part.
		node, bodyKnown := n.inline()
		if !bodyKnown {
			node = n.Node
		}
		at := c.file + ": " + c.part
		if err := checkNodeAlone(at, &node, c.keys); err != nil {
			return err
		}
		if err := stageAlone(at, &node, bodyKnown); err != nil {
			return err
		}
		if node.Kind == KindAgent || node.Kind == KindLoop {
			if err := checkNodeOutput(node); err != nil {
				return fmt.Errorf("%s: %w", at, err)
			}
			for _, r := range node.Reviewers {
				if err := checkReviewerOutput(fmt.Sprintf("node %s: reviewer %s", node.ID, r.ID), r); err != nil {
					return fmt.Errorf("%s: %w", at, err)
				}
			}
		}
		if err := c.nodes(n.Body); err != nil {
			return err
		}
	}
	return nil
}

// graphSets are the fields of an inline node a graph's parameter may set, and the kinds that fit (spec §3.5), and
// the key of a use's own reference, which a parameter of the same kind sets.
var (
	graphSets = map[string][]ParamKind{
		"attempts": {ParamCount}, "max_turns": {ParamCount}, "max_tokens": {ParamTokens}, "timeout": {ParamDuration},
		"role": {ParamRole}, "returns": {ParamCount}, "parallel": {ParamCount}, "reviews": {ParamCount},
		"scenarios_timeout": {ParamDuration},
	}
	useRefSets = map[string]ParamKind{"step": ParamStep, "loop": ParamLoop, "graph": ParamGraph}
)

// GraphSetFields lists, sorted, the fields of an inline node a graph's parameter may set (spec §3.5's graph list).
func GraphSetFields() []string { return slices.Sorted(maps.Keys(graphSets)) }

// GraphSetKind returns the kind of parameter that sets a field of GraphSetFields, and false for any other name.
func GraphSetKind(field string) (ParamKind, bool) {
	kinds, ok := graphSets[field]
	if !ok {
		return "", false
	}
	return kinds[0], true
}

// neverSet is spec §3.5's list of what no parameter may set (design §7.4). A loop's implementer: leaf is a value,
// not a field: the resolver refuses it.
var neverSet = []string{"kind", "gate", "reruns", "deviation_from", "back_to", "checks", "acceptance", "generated",
	"realm", "repo", "run", "scratch", "read_only", "when", "input", "output", "from", "to", "leaves", "parts", "creates", "over",
	"assemble", "render", "prompt", "nodes"}

// fieldName is the form of a node's field, which may hold an underscore; a parameter's name holds none.
var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// param checks one parameter of the graph: its name, the form of its sets (a path of node ids, dots between them,
// then a field of graphSets, a use's step, loop or graph, or a parameter name of the part a use names) and its
// declaration. Where the last name is a field the kind fits only one way (max_turns, max_tokens, a use's
// reference), the kind is checked here; for a name that may also be a parameter of the used part, and for whether
// the path reaches a node at all, it is the resolver's.
func (c *partCheck) param(n string, p Param) error {
	if strings.Contains(n, "--") {
		return c.reserved("the parameter name " + n)
	}
	who := fmt.Sprintf("parameter %s of %s", n, c.part)
	path := strings.Split(p.Sets, ".")
	last := path[len(path)-1]
	form := len(path) >= 2
	for _, id := range path[:len(path)-1] {
		form = form && partName.MatchString(id)
		if partName.MatchString(id) && strings.Contains(id, "--") {
			return fmt.Errorf("%s sets %s: the node id %s holds %q, which is reserved for includes", who, p.Sets, id, "--")
		}
	}
	switch {
	case !form || !fieldName.MatchString(last) && !partName.MatchString(last):
		return fmt.Errorf("%s sets %s, which is not a path of node ids, dots between them, then a field or a parameter of a use", who, p.Sets)
	case slices.Contains(neverSet, last):
		return fmt.Errorf("%s sets %s, which no parameter may set", who, p.Sets)
	case strings.Contains(last, "--"):
		return fmt.Errorf("%s sets %s: %s holds %q, which is reserved for includes", who, p.Sets, last, "--")
	}
	if kind, ok := useRefSets[last]; ok && p.Kind != kind {
		return fmt.Errorf("%s sets %s, which a %s parameter cannot set: a use's %s is set by a %s parameter", who, p.Sets, p.Kind, last, kind)
	}
	if kinds, ok := graphSets[last]; ok && !partName.MatchString(last) && !slices.Contains(kinds, p.Kind) {
		return fmt.Errorf("%s sets %s, which a %s parameter cannot set", who, p.Sets, p.Kind)
	}
	if _, ok := graphSets[last]; !ok && !partName.MatchString(last) {
		return fmt.Errorf("%s sets %s, which no parameter may set", who, p.Sets)
	}
	return checkParamDecl(c.part, n, p)
}
