package process

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ouroboric-dev/gungnir"
	"github.com/ouroboric-dev/gungnir/schema"
)

// The layers a parameter's value comes from (spec §3.8): --set, factory.yaml, a graph (a use's with, or a graph
// parameter's default) and a step's or a loop's default.
const (
	layerRun     = "run"
	layerFactory = "factory"
	layerGraph   = "graph"
	layerPart    = "part"
)

// given is a value a parameter of a part takes from outside the part (spec §3.5): for the graph ygg run runs, from
// --set or factory.yaml; inside it, from a use's with, or from the graph parameter whose sets reaches it.
type given struct {
	value  any    // as written (--set, factory.yaml, with), or the reaching parameter's value
	layer  string // run, factory or graph
	by     *reach // the graph parameter that gives it; nil for --set, factory.yaml and a with
	origin string // for the layers run and factory, the parameter of the top graph the operator gave it to
}

// reach is the value of a graph parameter on its way to what its sets names (spec §3.5): a path of node ids,
// through bodies and includes, then a field of an inline node, a parameter of the part a use names, or a use's
// reference key.
type reach struct {
	path  []string // the node ids still to walk, from the scope at hand
	last  string   // what it sets on the node the path ends at
	value any      // normalised by the graph parameter's kind
	kind  schema.ParamKind
	layer string
	who   string // "parameter P of graph G sets S", for a refusal
	// origin is, for the layers run and factory, the parameter of the top graph the operator gave the value to: the
	// name a refusal of an operator's value names (--set NAME, factory.yaml params NAME).
	origin string
}

func (r reach) fail(format string, a ...any) error {
	return fmt.Errorf("%s: %s", r.who, fmt.Sprintf(format, a...))
}

// valued is a parameter of a part with the value it takes and the layer that gave it.
type valued struct {
	name   string
	prm    schema.Param
	value  any // normalised by prm.Value
	layer  string
	origin string // the given's origin
}

// params returns the parameters a part declares.
func (p *part) params() map[string]schema.Param {
	switch {
	case p.step != nil:
		return p.step.Params
	case p.loop != nil:
		return p.loop.Params
	case p.graph != nil:
		return p.graph.Params
	}
	return nil
}

// paramNames lists a part's parameters for a refusal: sorted, or "none".
func paramNames(params map[string]schema.Param) string {
	if len(params) == 0 {
		return "none"
	}
	return strings.Join(slices.Sorted(maps.Keys(params)), ", ")
}

// values returns the value of each parameter of part p, sorted by name, and records each in the process record
// under at, the path of the use (spec §3.8). This is the one place a value is chosen: what giv gives it (--set over
// factory.yaml for the graph ygg run runs, topGiven; a use's with or the graph parameter that reaches it inside),
// else the part's default. A name p does not declare, a reaching parameter of another kind, and a value outside its
// kind or bounds are refused, naming the part, the parameter and the layer.
func (x *expander) values(p *part, giv map[string]given, at string) ([]valued, error) {
	params := p.params()
	for _, name := range slices.Sorted(maps.Keys(giv)) {
		g := giv[name]
		prm, ok := params[name]
		switch {
		case !ok && g.by != nil:
			return nil, g.by.fail("%s declares no parameter %s (its parameters: %s)", p, name, paramNames(params))
		case !ok && g.layer == layerRun:
			return nil, fmt.Errorf("--set %s: %s declares no parameter %s (its parameters: %s)", name, p, name, paramNames(params))
		case !ok && g.layer == layerFactory:
			return nil, fmt.Errorf("factory.yaml params %s: %s declares no parameter %s (its parameters: %s)", name, p, name, paramNames(params))
		case !ok:
			return nil, fmt.Errorf("with %s: %s is not a parameter of %s (its parameters: %s)", name, name, p, paramNames(params))
		case g.by != nil && g.by.kind != prm.Kind:
			return nil, g.by.fail("parameter %s of %s is a %s: a %s parameter cannot set it", name, p, prm.Kind, g.by.kind)
		}
	}
	dflt := layerPart
	if p.level == schema.LevelGraph {
		dflt = layerGraph
	}
	out := make([]valued, 0, len(params))
	for _, name := range slices.Sorted(maps.Keys(params)) {
		prm := params[name]
		v, layer, origin := prm.Default, dflt, ""
		if g, ok := giv[name]; ok {
			v, layer, origin = g.value, g.layer, g.origin
		}
		val, err := prm.Value(v)
		if err != nil {
			return nil, fmt.Errorf("parameter %s of %s, its value from the %s: %v", name, p, layer, err)
		}
		if err := x.recordParam(flatPath(at, name), fmt.Sprintf("parameter %s of %s", name, p), val, layer); err != nil {
			return nil, err
		}
		out = append(out, valued{name: name, prm: prm, value: val, layer: layer, origin: origin})
	}
	return out, nil
}

// topGiven returns what --set and factory.yaml give the parameters of the graph ygg run runs: --set over
// factory.yaml (spec §3.5). A name the graph does not declare is refused, listing its parameters, and so is a
// factory.yaml value outside its kind or bounds that --set overrides.
func topGiven(top *part, run map[string]string, factory map[string]any) (map[string]given, error) {
	params := top.params()
	giv := map[string]given{}
	for _, name := range slices.Sorted(maps.Keys(run)) {
		if _, ok := params[name]; !ok {
			return nil, fmt.Errorf("--set %s: %s declares no parameter %s (its parameters: %s)", name, top, name, paramNames(params))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(factory)) {
		prm, ok := params[name]
		if !ok {
			return nil, fmt.Errorf("factory.yaml params %s: %s declares no parameter %s (its parameters: %s)", name, top, name, paramNames(params))
		}
		if _, err := prm.Value(factory[name]); err != nil {
			return nil, fmt.Errorf("parameter %s of %s, its value from the %s: %v", name, top, layerFactory, err)
		}
		giv[name] = given{value: factory[name], layer: layerFactory, origin: name}
	}
	for name, v := range run {
		giv[name] = given{value: v, layer: layerRun, origin: name}
	}
	return giv, nil
}

// recordParam records a parameter's value at its path, and refuses a second parameter at the same path: two
// parameters of graphs included with no id (spec §3.6), whose paths take no segment from their use.
func (x *expander) recordParam(path, who string, val any, layer string) error {
	if other, dup := x.paramBy[path]; dup {
		return fmt.Errorf("%s and %s are both at the path %s in the process record: a graph included with no id adds its parameters at the path of its use; give one of the uses an id (spec §3.8)", other, who, path)
	}
	x.paramBy[path] = who
	if d, ok := val.(schema.Duration); ok {
		s, err := duration(d)
		if err != nil {
			return fmt.Errorf("%s: %w", who, err)
		}
		val = s
	}
	x.params = append(x.params, schema.ProcessParam{Path: path, Value: val, Layer: layer})
	return nil
}

// recordParams returns the parameters recorded, sorted by path.
func (x *expander) recordParams() []schema.ProcessParam {
	out := slices.Clone(x.params)
	if out == nil {
		out = []schema.ProcessParam{}
	}
	slices.SortFunc(out, func(a, b schema.ProcessParam) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// flatPath is the path of a parameter or a node in the process record: the node ids from the top graph, dots
// between them, through bodies and includes by their ids, as a sets of the top graph names it (spec §3.5, §3.8). A
// graph included with no id adds no id: its nodes are named as if they were inline, in the record and in a sets
// (ruling P17), and its parameters sit at its use's path.
func flatPath(at, name string) string {
	if at == "" {
		return name
	}
	if name == "" {
		return at
	}
	return at + "." + name
}

// graphParams returns the reaches of the graph parameters of frame f's part, from their values (spec §3.5). A
// parameter of kind graph whose value is not its default must hold every gate of the default's (keepsGates).
func (x *expander) graphParams(f *frame, vals []valued) ([]reach, error) {
	out := make([]reach, 0, len(vals))
	for _, v := range vals {
		if v.prm.Kind == schema.ParamGraph {
			if err := x.keepsGates(f, v); err != nil {
				return nil, err
			}
		}
		path := strings.Split(v.prm.Sets, ".")
		out = append(out, reach{
			path: path[:len(path)-1], last: path[len(path)-1], value: v.value, kind: v.prm.Kind, layer: v.layer,
			who: fmt.Sprintf("parameter %s of %s sets %s", v.name, f.g, v.prm.Sets), origin: v.origin,
		})
	}
	return out, nil
}

// split returns the reaches that end at the node of the id (here) and those that go on below it, their paths taken
// past it. Two that end at the node and set the same thing are refused: a field or a parameter is set once.
func split(rs []reach, id string) (here, below []reach, err error) {
	for _, r := range rs {
		switch {
		case r.path[0] != id:
		case len(r.path) == 1:
			for _, h := range here {
				if h.last == r.last {
					return nil, nil, fmt.Errorf("%s, and %s: %s of node %s is set twice; one parameter sets a field or a parameter (spec §3.7)", h.who, r.who, r.last, id)
				}
			}
			here = append(here, r)
		default:
			r.path = r.path[1:]
			below = append(below, r)
		}
	}
	return here, below, nil
}

// useGiven returns the reference a use of a part takes, and what its parameters are given: its with, and the
// graph parameters that reach it. A reach of the use's key (step, loop or graph) sets its reference. A with on a
// parameter that a graph parameter also reaches is refused: a value is either fixed or exposed (spec §3.5).
func useGiven(who string, n schema.PartNode, lv schema.Level, ref schema.Ref, here []reach) (schema.Ref, map[string]given, error) {
	giv := map[string]given{}
	for name, w := range n.With {
		giv[name] = given{value: w, layer: layerGraph}
	}
	for _, r := range here {
		if _, key := map[string]bool{"step": true, "loop": true, "graph": true}[r.last]; key {
			if r.last != singular(lv) {
				return ref, nil, r.fail("node %s is a use of a %s: its reference is set by %s.%s", n.ID, singular(lv), n.ID, singular(lv))
			}
			set, err := schema.ParseRef(r.value.(string))
			if err != nil {
				return ref, nil, r.fail("%v", err)
			}
			ref = set
			continue
		}
		if _, fixed := n.With[r.last]; fixed {
			return ref, nil, fmt.Errorf("%s: with %s: %s, which the with fixes: a value is either fixed or exposed, never both (spec §3.5)", who, r.last, r.who)
		}
		giv[r.last] = given{value: r.value, layer: r.layer, by: &r, origin: r.origin}
	}
	return ref, giv, nil
}

// reviewerGiven returns what the reaches that go on past a use of a loop give its reviewers' steps, by reviewer id
// (spec §3.5): each reach's path is one reviewer's id, and it sets a parameter of that reviewer's step. own are the
// ids of the loop's own reviewers (ownReviewers), held those the run's loop holds, and at is the use's path in the
// process record, which names the loop. An id that is none of own is refused, whatever gave the value. An id the
// run's reviewers value removed is skipped when the value is not the operator's, so a graph that exposes a reviewer's
// parameter still runs without that reviewer, and refused when it came from --set or factory.yaml. A parameter set
// twice is refused as at any node (split).
func reviewerGiven(below []reach, own, held []string, at string) (map[string]map[string]given, error) {
	ids := func(list []string) string {
		if len(list) == 0 {
			return "none"
		}
		return strings.Join(slices.Compact(slices.Sorted(slices.Values(list))), ", ")
	}
	var kept []reach
	for _, r := range below {
		id := r.path[0]
		switch {
		case !slices.Contains(own, id):
			return nil, r.fail("the loop %s has no reviewer %s (its reviewers: %s)", at, id, ids(own))
		case slices.Contains(held, id):
			kept = append(kept, r)
		case r.layer == layerRun:
			return nil, fmt.Errorf("--set %s: the loop %s has no reviewer %s in this run (its reviewers: %s)", r.origin, at, id, ids(held))
		case r.layer == layerFactory:
			return nil, fmt.Errorf("factory.yaml params %s: the loop %s has no reviewer %s in this run (its reviewers: %s)", r.origin, at, id, ids(held))
		}
	}
	out := map[string]map[string]given{}
	for _, id := range held {
		here, _, err := split(kept, id)
		if err != nil {
			return nil, err
		}
		for _, r := range here {
			if out[id] == nil {
				out[id] = map[string]given{}
			}
			out[id][r.last] = given{value: r.value, layer: r.layer, by: &r, origin: r.origin}
		}
	}
	return out, nil
}

// fieldNodes are the kinds of node that hold each field of an inline node a graph parameter may set
// (schema.GraphSetFields, spec §3.5), from graph.schema.json. The kind of parameter that sets it is schema's
// (schema.GraphSetKind).
var fieldNodes = map[string][]schema.NodeKind{
	"attempts":          {schema.KindLoop, schema.KindFanout},
	"max_turns":         {schema.KindAgent, schema.KindLoop},
	"max_tokens":        {schema.KindAgent, schema.KindLoop},
	"timeout":           {schema.KindExec, schema.KindAgent, schema.KindLoop, schema.KindMerge, schema.KindPointer},
	"role":              {schema.KindAgent, schema.KindLoop},
	"returns":           {schema.KindMerge, schema.KindPointer, schema.KindTasks},
	"parallel":          {schema.KindFanout},
	"reviews":           {schema.KindFanout},
	"scenarios_timeout": {schema.KindLoop},
}

// setFields sets on the flat node of an inline node the fields the reaches that end at it name. Each must be a
// field of spec §3.5's list, of the reach's kind, that a node of its kind holds, and that the part does not write
// (ruling P7: a field is written or set, never both).
func setFields(flat *schema.Node, written schema.Node, id string, here []reach) error {
	for _, r := range here {
		kind, ok := schema.GraphSetKind(r.last)
		nodes := fieldNodes[r.last]
		switch {
		case !ok:
			return r.fail("node %s is an inline node, and %s is not a field a parameter may set on one (%s)", id, r.last, strings.Join(schema.GraphSetFields(), ", "))
		case kind != r.kind:
			return r.fail("a %s parameter cannot set %s, a %s", r.kind, r.last, kind)
		case !slices.Contains(nodes, written.Kind):
			kinds := make([]string, len(nodes))
			for i, k := range nodes {
				kinds[i] = article(string(k))
			}
			return r.fail("node %s is %s: %s is a field of %s", id, article(string(written.Kind)), r.last, orList(kinds))
		}
		var was bool
		switch r.last {
		case "attempts":
			was, flat.Attempts = written.Attempts != 0, r.value.(int)
		case "max_turns":
			was, flat.MaxTurns = written.MaxTurns != 0, r.value.(int)
		case "max_tokens":
			was, flat.MaxTokens = written.MaxTokens != 0, r.value.(int)
		case "timeout":
			was, flat.Timeout = written.Timeout != 0, r.value.(schema.Duration)
		case "scenarios_timeout":
			was, flat.ScenariosTimeout = written.ScenariosTimeout != 0, r.value.(schema.Duration)
		case "role":
			was, flat.Role = written.Role != "", r.value.(string)
		case "returns":
			was, flat.Returns = written.Returns != 0, r.value.(int)
		case "parallel":
			was, flat.Parallel = written.Parallel != 0, r.value.(int)
		case "reviews":
			was, flat.Reviews = written.Reviews != "", strconv.Itoa(r.value.(int))
		}
		if was {
			return r.fail("node %s writes %s: a field is written in the part or set by a parameter, never both (spec §3.5)", id, r.last)
		}
	}
	return nil
}

// article puts a or an before a word.
func article(w string) string {
	if strings.ContainsRune("aeiou", rune(w[0])) {
		return "an " + w
	}
	return "a " + w
}

// orList joins words as "a, b or c".
func orList(words []string) string {
	if len(words) == 1 {
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// keepsGates refuses a value of a parameter of kind graph, of frame f's part, that holds fewer approval points than
// the parameter's default (spec §3.5): each graph is resolved as the part would include it, with its own
// parameters at their defaults, and its gates are counted by approval point, bodies and includes included.
func (x *expander) keepsGates(f *frame, v valued) error {
	dflt, err := v.prm.Value(v.prm.Default)
	if err != nil || dflt == v.value {
		return err
	}
	fail := func(err error) error {
		return fmt.Errorf("parameter %s of %s, its value from the %s: %w", v.name, f.g, v.layer, err)
	}
	want, err := x.approvalPoints(f, dflt.(string))
	if err != nil {
		return fail(err)
	}
	got, err := x.approvalPoints(f, v.value.(string))
	if err != nil {
		return fail(err)
	}
	for _, g := range slices.Sorted(maps.Keys(want)) {
		if got[g] < want[g] {
			return fail(fmt.Errorf("%s holds fewer approval points than %s: it lacks %s", v.value, dflt, g))
		}
	}
	return nil
}

// approvalPoints resolves the graph ref as frame f's part would include it and counts its gates by approval point.
// A ref already in f's chain is an include cycle.
func (x *expander) approvalPoints(f *frame, ref string) (map[gungnir.Gate]int, error) {
	r, err := schema.ParseRef(ref)
	if err != nil {
		return nil, err
	}
	if slices.Contains(f.chain, r.String()) {
		return nil, fmt.Errorf("an include cycle: %s", strings.Join(append(slices.Clone(f.chain), r.String()), " -> "))
	}
	p, err := x.part(f.g, r, schema.LevelGraph)
	if err != nil {
		return nil, err
	}
	child := &frame{g: p, chain: append(slices.Clone(f.chain), r.String()), via: ", counted for its approval points", own: ownIDs(p.graph.Nodes), taken: map[string]bool{}}
	nodes, err := x.withDefaults(child)
	if err != nil {
		return nil, err
	}
	out := map[gungnir.Gate]int{}
	var count func([]schema.Node)
	count = func(nodes []schema.Node) {
		for _, n := range nodes {
			if n.Kind == schema.KindGate {
				out[n.Gate]++
			}
			count(n.Body)
		}
	}
	count(nodes)
	return out, nil
}

// withDefaults expands the part of f with its own parameters at their defaults. It uses Resolve's own expansion, into
// an expander of its own that shares the reader, so the flat graph, its files and its record are untouched. Each input
// binds to a node of its own name.
func (x *expander) withDefaults(f *frame) ([]schema.Node, error) {
	sub := &expander{reader: x.reader, files: map[string][]byte{}, nodes: map[string]source{}, keys: map[string]source{}, paramBy: map[string]string{}}
	vals, err := sub.values(f.g, nil, "")
	if err != nil {
		return nil, err
	}
	rs, err := sub.graphParams(f, vals)
	if err != nil {
		return nil, err
	}
	inner := scope{}
	for _, in := range f.g.graph.Inputs {
		inner[in] = in
	}
	return sub.expand(f, f.g.graph.Nodes, inner, "", rs)
}
