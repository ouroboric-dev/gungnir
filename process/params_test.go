package process

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// layeredParams are the parameters of layered: they reach a step use, a loop use in a foreach body and two fields
// of an inline node.
const layeredParams = `  attempts: { kind: count, default: 5, min: 1, max: 8, sets: tasks.implement.attempts }
  plan-turns: { kind: count, default: 30, min: 1, max: 99, sets: plan.turns }
  spec-turns: { kind: count, default: 40, min: 1, max: 60, sets: spec.max_turns }
  spec-time: { kind: duration, default: 20m, sets: spec.timeout }
`

// layeredNodes are the nodes of layered: a second use of the plan step fixes its turns with with.
const layeredNodes = docNodes + `  - id: plan
    step: jormungandr/plan
  - id: replan
    step: jormungandr/plan
    with: { turns: 20 }
  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }
  - { id: plan-gate, kind: gate, gate: plan, reruns: plan }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: implement
        loop: jormungandr/implement
      - { id: land, kind: merge, realm: leaf, back_to: implement }
`

var layered = layersWith("", "")

// layersWith is the graph layers with the parameter declarations of more added, and nodes for its nodes when nodes is
// not "".
func layersWith(more, nodes string) tree {
	if nodes == "" {
		nodes = layeredNodes
	}
	return graphOf("layers", "params:\n"+layeredParams+more, nodes)
}

// drafting is an included graph: two uses of the plan step, the first's turns exposed as its parameter turns.
var drafting = graphOf("drafting", "inputs: [spec, design]\noutputs: [draft]\nparams:\n  turns: { kind: count, default: 10, min: 1, max: 50, sets: draft.turns }\n",
	"  - id: draft\n    step: jormungandr/plan\n  - id: redraft\n    step: jormungandr/plan\n")

// nested includes drafting three times: as d, whose turns a parameter of its own sets, and whose redraft's turns
// another sets through the include; as e, with turns fixed by with; and as f, at its defaults.
func nested(params, uses string) tree {
	if uses == "" {
		uses = "  - { graph: voluspa/drafting, id: d }\n  - { graph: voluspa/drafting, id: e, with: { turns: 15 } }\n  - { graph: voluspa/drafting, id: f }\n"
	}
	return graphOf("nest", "params:\n  draft-turns: { kind: count, default: 22, min: 1, max: 50, sets: d.turns }\n"+
		"  deep-turns: { kind: count, default: 44, min: 1, max: 50, sets: d.redraft.turns }\n"+params, docNodes+uses)
}

func paramsAt(t *testing.T, res *Resolved) []schema.ProcessParam {
	t.Helper()
	got := res.Record.Params
	if !slices.IsSortedFunc(got, func(a, b schema.ProcessParam) int { return strings.Compare(a.Path, b.Path) }) {
		t.Errorf("Record.Params are not sorted by path: %+v", got)
	}
	return got
}

func wantParams(t *testing.T, what string, got []schema.ProcessParam, want ...schema.ProcessParam) {
	t.Helper()
	if !equal(got, want) {
		t.Errorf("%s: Record.Params =\n %+v\nwant\n %+v", what, got, want)
	}
}

func p(path string, value any, layer string) schema.ProcessParam {
	return schema.ProcessParam{Path: path, Value: value, Layer: layer}
}

func TestTheNearestLayerWinsForAGraphsParameters(t *testing.T) {
	trees := map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(layered)}
	res := mustResolve(t, request("voluspa/layers", trees))
	wantParams(t, "the defaults", paramsAt(t, res),
		p("attempts", 5, "graph"), p("plan-turns", 30, "graph"), p("plan.turns", 30, "graph"), p("replan.turns", 20, "graph"),
		p("spec-time", "20m", "graph"), p("spec-turns", 40, "graph"), p("tasks.implement.attempts", 5, "graph"),
		p("tasks.implement.quality.turns", 12, "part"))

	// The top graph's parameters: --set, then factory.yaml, then the graph's default.
	req := request("voluspa/layers", trees)
	req.Run = map[string]string{"attempts": "7", "spec-time": "1h"}
	req.Factory = map[string]any{"attempts": 6, "plan-turns": 35}
	res = mustResolve(t, req)
	wantParams(t, "run and factory", paramsAt(t, res),
		p("attempts", 7, "run"), p("plan-turns", 35, "factory"), p("plan.turns", 35, "factory"), p("replan.turns", 20, "graph"),
		p("spec-time", "1h", "run"), p("spec-turns", 40, "graph"), p("tasks.implement.attempts", 7, "run"),
		p("tasks.implement.quality.turns", 12, "part"))
	if n := byID(t, res.Flat, "plan"); n.MaxTurns != 35 {
		t.Errorf("plan's max_turns = %d, want 35 (factory, through plan-turns)", n.MaxTurns)
	}
	if n := byID(t, res.Flat, "replan"); n.MaxTurns != 20 {
		t.Errorf("replan's max_turns = %d, want 20 (its with)", n.MaxTurns)
	}
	if n := byID(t, res.Flat, "spec"); n.MaxTurns != 40 || n.Timeout != schema.Duration(time.Hour) {
		t.Errorf("spec's max_turns, timeout = %d, %v; want 40 and 1h (fields of an inline node)", n.MaxTurns, time.Duration(n.Timeout))
	}
	impl := byID(t, res.Flat, "implement")
	if impl.Attempts != 7 || impl.Reviewers[1].ID != "quality" || impl.Reviewers[1].MaxTurns != 12 {
		t.Errorf("implement = attempts %d, reviewers %+v; want 7 (run) and quality at its part's 12", impl.Attempts, impl.Reviewers)
	}

	// The record names the graph, its version, whether a library was local, and the flat graph's hash. The skills
	// hash and the fingerprint are Odin's.
	sum := sha256.Sum256(res.FlatYAML)
	r := res.Record
	if r.Schema != string(schema.ContractProcess) || r.Graph != "voluspa/layers" || r.Version != "1.2.0" || r.Local ||
		r.FlatSHA256 != hex.EncodeToString(sum[:]) || r.SkillsSHA256 != "" || r.Fingerprint != "" {
		t.Errorf("Record = schema %q, graph %q, version %q, local %v, flat %q, skills %q, fingerprint %q",
			r.Schema, r.Graph, r.Version, r.Local, r.FlatSHA256, r.SkillsSHA256, r.Fingerprint)
	}
	local := request("voluspa/layers", trees)
	lib := local.Libraries["jormungandr"]
	lib.Local, lib.Commit = true, ""
	local.Libraries["jormungandr"] = lib
	if res := mustResolve(t, local); !res.Record.Local {
		t.Errorf("a local library: Record.Local = false")
	}

	// Inside: a use's with, then the graph parameter whose sets reaches it (through an include too), then the part's
	// default. Paths go through includes by their ids, as a sets does.
	trees = map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(nested("", ""), drafting)}
	res = mustResolve(t, request("voluspa/nest", trees))
	wantParams(t, "includes", paramsAt(t, res),
		p("d.draft.turns", 22, "graph"), p("d.redraft.turns", 44, "graph"), p("d.turns", 22, "graph"),
		p("deep-turns", 44, "graph"), p("draft-turns", 22, "graph"),
		p("e.draft.turns", 15, "graph"), p("e.redraft.turns", 25, "part"), p("e.turns", 15, "graph"),
		p("f.draft.turns", 10, "graph"), p("f.redraft.turns", 25, "part"), p("f.turns", 10, "graph"))
	for id, want := range map[string]int{"d--draft": 22, "d--redraft": 44, "e--draft": 15, "e--redraft": 25, "f--draft": 10, "f--redraft": 25} {
		if n := byID(t, res.Flat, id); n.MaxTurns != want {
			t.Errorf("%s's max_turns = %d, want %d", id, n.MaxTurns, want)
		}
	}
	req = request("voluspa/nest", trees)
	req.Run = map[string]string{"draft-turns": "33"}
	res = mustResolve(t, req)
	got := paramsAt(t, res)
	for _, w := range []schema.ProcessParam{p("d.draft.turns", 33, "run"), p("d.turns", 33, "run"), p("draft-turns", 33, "run"), p("e.turns", 15, "graph")} {
		if !slices.ContainsFunc(got, func(x schema.ProcessParam) bool { return equal(x, w) }) {
			t.Errorf("--set draft-turns=33: Record.Params lacks %+v: %+v", w, got)
		}
	}

	// The same request gives the same record, Params in the same order.
	first := mustResolve(t, req).Record
	for range 4 {
		if again := mustResolve(t, req).Record; !equal(again, first) {
			t.Fatalf("the record differs:\n%+v\n%+v", first, again)
		}
	}
}

func TestAGraphFixesWhatItDoesNotExpose(t *testing.T) {
	trees := map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(layered)}

	// A use's parameter the graph does not expose cannot be set from outside it.
	req := request("voluspa/layers", trees)
	req.Run = map[string]string{"plan.turns": "3"}
	_, err := Resolve(req)
	wantErr(t, "--set of a use's parameter", err, "voluspa/layers", "plan.turns", "its parameters: attempts, plan-turns, spec-time, spec-turns")

	// A value is either fixed or exposed: a with on a parameter its own graph's parameter sets is refused.
	fixed := strings.Replace(layeredNodes, "    step: jormungandr/plan\n  - id: replan", "    step: jormungandr/plan\n    with: { turns: 12 }\n  - id: replan", 1)
	_, err = Resolve(request("voluspa/layers", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(layersWith("", fixed))}))
	wantErr(t, "a with on an exposed step parameter", err, "voluspa/layers", "node plan", "with turns",
		"parameter plan-turns of graph voluspa/layers sets plan.turns", "a value is either fixed or exposed")
	nest := nested("", "  - { graph: voluspa/drafting, id: d, with: { turns: 5 } }\n")
	_, err = Resolve(request("voluspa/nest", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(nest, drafting)}))
	wantErr(t, "a with on an exposed graph parameter", err, "voluspa/nest", "voluspa/drafting as d", "with turns",
		"parameter draft-turns of graph voluspa/nest sets d.turns", "a value is either fixed or exposed")

	// What a part writes is fixed: a graph parameter cannot set a field an inline node writes (ruling P7).
	_, err = Resolve(request("voluspa/layers", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(layersWith(
		"  spec-role: { kind: role, default: planner, sets: spec.role }\n", ""))}))
	wantErr(t, "a written field", err, "parameter spec-role of graph voluspa/layers sets spec.role", "node spec writes role", "never both")

	// A field or a parameter is set once: by two parameters of one graph, or by one through an include and one of the
	// included graph.
	_, err = Resolve(request("voluspa/layers", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(layersWith(
		"  more-turns: { kind: count, default: 9, min: 1, max: 50, sets: plan.turns }\n", ""))}))
	wantErr(t, "two parameters of one graph", err, "voluspa/layers", "more-turns", "plan-turns", "plan.turns", "set twice")
	through := nested("  f-turns: { kind: count, default: 9, min: 1, max: 50, sets: f.draft.turns }\n", "")
	_, err = Resolve(request("voluspa/nest", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(through, drafting)}))
	wantErr(t, "through an include and from inside it", err, "parameter f-turns of graph voluspa/nest sets f.draft.turns",
		"parameter turns of graph voluspa/drafting sets draft.turns", "set twice")

	// A path reaches a node, then a field that fits it, or a parameter its part declares, of the same kind (the
	// PL-T02 review's deferred check), and the refusal names the graph, the parameter and the path.
	paths := []struct{ name, decl, want string }{
		{"no such node", "  x: { kind: count, default: 3, min: 1, max: 9, sets: nowhere.max_turns }\n", "no node nowhere"},
		{"no such body node", "  x: { kind: count, default: 3, min: 1, max: 9, sets: tasks.nowhere.attempts }\n", "no node nowhere"},
		{"attempts on an agent", "  x: { kind: count, default: 3, min: 1, max: 9, sets: spec.attempts }\n", "node spec is an agent: attempts is a field of a loop or a fanout"},
		{"a field not in the list", "  x: { kind: count, default: 3, min: 1, max: 9, sets: spec.turns }\n", "turns is not a field a parameter may set"},
		{"a kind that does not fit a field", "  x: { kind: tokens, default: 3, sets: tasks.land.timeout }\n", "a tokens parameter cannot set timeout"},
		{"an undeclared parameter of a use", "  x: { kind: count, default: 3, min: 1, max: 9, sets: plan.rounds }\n", "step jormungandr/plan declares no parameter rounds (its parameters: turns)"},
		{"a kind that does not fit a use's parameter", "  x: { kind: tokens, default: 3, sets: notes.turns }\n", "parameter turns of step jormungandr/plan is a count: a tokens parameter cannot set it"},
		{"a path below a step", "  x: { kind: count, default: 3, min: 1, max: 9, sets: plan.inner.turns }\n", "node plan is a use of step jormungandr/plan, which holds no nodes"},
		{"a path below an inline node", "  x: { kind: count, default: 3, min: 1, max: 9, sets: spec.inner.max_turns }\n", "node spec holds no nodes"},
		{"a step use's reference by loop", "  x: { kind: loop, default: jormungandr/implement, sets: plan.loop }\n", "node plan is a use of a step: its reference is set by plan.step"},
	}
	// notes is a third use of the plan step, whose turns no other parameter sets.
	notes := layeredNodes + "  - id: notes\n    step: jormungandr/plan\n"
	for _, c := range paths {
		_, err := Resolve(request("voluspa/layers", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(layersWith(c.decl, notes))}))
		set := strings.TrimSuffix(strings.Split(c.decl, "sets: ")[1], " }\n")
		wantErr(t, c.name, err, "parameter x of graph voluspa/layers sets "+set, c.want)
	}

	// A use's own reference is set by its key: the loop a foreach runs, by a parameter of kind loop.
	other := jormungandr.with(tree{"loops/careful/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"], "name: implement", "name: careful", 1)})
	res := mustResolve(t, request("voluspa/layers", map[string]tree{"jormungandr": other, "voluspa": voluspaOf(layersWith(
		"  impl: { kind: loop, default: jormungandr/careful, sets: tasks.implement.loop }\n", ""))}))
	if src := res.Record.Sources["implement"]; !equal(src, []string{"voluspa/layers", "jormungandr/careful"}) {
		t.Errorf("a loop use's reference set by a parameter: Sources[implement] = %v", src)
	}

	// A path goes through an include by its id, to a field of an inline node there that the part leaves unwritten.
	unset := tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "    parallel: 1\n", "", 1)}
	product := graphOf("product", "params:\n  par: { kind: count, default: 3, min: 1, max: 4, sets: ui.ui-design.parallel }\n",
		docNodes+"  - { graph: voluspa/ui-design, id: ui }\n")
	res = mustResolve(t, request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(product, uiDesign.with(unset))}))
	if n := byID(t, res.Flat, "ui--ui-design"); n.Parallel != 3 {
		t.Errorf("ui--ui-design's parallel = %d, want 3", n.Parallel)
	}
	wantParams(t, "through an include", paramsAt(t, res), p("par", 3, "graph"))
	_, err = Resolve(request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(product, uiDesign)}))
	wantErr(t, "a field the included part writes", err, "parameter par of graph voluspa/product sets ui.ui-design.parallel", "node ui-design writes parallel", "never both")
}

func TestAValueIsParsedByItsKindAndBounds(t *testing.T) {
	trees := map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(layered)}
	cases := []struct {
		name    string
		run     map[string]string
		factory map[string]any
		want    []string
	}{
		{"a count above max", map[string]string{"attempts": "11"}, nil, []string{"parameter attempts of graph voluspa/layers, its value from the run: 11 is outside 1 to 8"}},
		{"a count that is no number", map[string]string{"attempts": "many"}, nil, []string{"parameter attempts of graph voluspa/layers, its value from the run", "not a whole number"}},
		{"a count below min, from factory.yaml", nil, map[string]any{"attempts": 0}, []string{"parameter attempts of graph voluspa/layers, its value from the factory: 0 is outside 1 to 8"}},
		{"a list for a count", nil, map[string]any{"attempts": []any{"3"}}, []string{"parameter attempts of graph voluspa/layers, its value from the factory"}},
		{"a bad factory value under a run value", map[string]string{"attempts": "7"}, map[string]any{"attempts": "lots"}, []string{"parameter attempts of graph voluspa/layers, its value from the factory"}},
		{"a duration in words", map[string]string{"spec-time": "30 minutes"}, nil, []string{"parameter spec-time of graph voluspa/layers, its value from the run", "not a duration"}},
		{"a value beyond the used part's bounds", map[string]string{"plan-turns": "70"}, nil, []string{"parameter turns of step jormungandr/plan, its value from the run: 70 is outside 1 to 50", "node plan"}},
		{"an undeclared name in --set", map[string]string{"rounds": "2"}, nil, []string{"--set rounds", "graph voluspa/layers declares no parameter rounds (its parameters: attempts, plan-turns, spec-time, spec-turns)"}},
		{"an undeclared name in factory.yaml", nil, map[string]any{"rounds": 2}, []string{"factory.yaml params", "graph voluspa/layers declares no parameter rounds (its parameters: attempts, plan-turns, spec-time, spec-turns)"}},
	}
	for _, c := range cases {
		req := request("voluspa/layers", trees)
		req.Run, req.Factory = c.run, c.factory
		_, err := Resolve(req)
		wantErr(t, c.name, err, c.want...)
	}

	// A graph with no parameters names none.
	req := request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("software", software)})
	req.Run = map[string]string{"attempts": "3"}
	_, err := Resolve(req)
	wantErr(t, "a graph with no parameters", err, "graph voluspa/software declares no parameter attempts (its parameters: none)")

	// Values of each kind, as --set gives them and as factory.yaml decodes them.
	kinds := graphOf("kinds", `params:
  budget: { kind: tokens, default: 0, sets: spec.max_tokens }
  who: { kind: role, default: planner, sets: plan.who }
`, docNodes+"  - id: plan\n    step: jormungandr/plan\n")
	who := jormungandr.with(tree{"steps/plan/step.yaml": strings.Replace(jormungandr["steps/plan/step.yaml"], "role: planner\n", "", 1) +
		"  who: { kind: role, default: planner, sets: role }\n"})
	ktrees := map[string]tree{"jormungandr": who, "voluspa": voluspaOf(kinds)}
	req = request("voluspa/kinds", ktrees)
	req.Run = map[string]string{"budget": "9000", "who": "architect"}
	res := mustResolve(t, req)
	if n := byID(t, res.Flat, "spec"); n.MaxTokens != 9000 {
		t.Errorf("spec's max_tokens = %d, want 9000", n.MaxTokens)
	}
	if n := byID(t, res.Flat, "plan"); n.Role != "architect" {
		t.Errorf("plan's role = %q, want architect", n.Role)
	}
	wantParams(t, "kinds", paramsAt(t, res), p("budget", 9000, "run"), p("plan.turns", 25, "part"), p("plan.who", "architect", "run"), p("who", "architect", "run"))
	for name, bad := range map[string]map[string]string{
		"tokens below 0":     {"budget": "-1"},
		"a role in capitals": {"who": "Architect"},
	} {
		req.Run = bad
		_, err := Resolve(req)
		wantErr(t, name, err, "graph voluspa/kinds, its value from the run")
	}

	// The first refusal is the same each time: names in order.
	req = request("voluspa/layers", trees)
	req.Run = map[string]string{"zeta": "1", "alpha": "1", "attempts": "99"}
	req.Factory = map[string]any{"beta": 1}
	for range 5 {
		_, err := Resolve(req)
		wantErr(t, "two undeclared names", err, "--set alpha")
	}
}

// gates is a graph part of voluspa, included with the input spec: an agent, then a gate of each approval point given.
func gates(name, head string, points ...string) tree {
	nodes := "  - { id: work, kind: agent, role: planner, prompt: prompts/plan.md, scratch: true, input: [spec, rejection], output: ygg.plan/v1 }\n"
	for i, g := range points {
		nodes += "  - { id: gate-" + string(rune('a'+i)) + ", kind: gate, gate: " + g + " }\n"
	}
	return graphOf(name, "inputs: [spec]\n"+head, nodes)
}

// picks is a top graph whose parameter flow, of kind graph with the default given, sets the graph its use r includes.
func picks(name, def string) tree {
	return graphOf(name, "params:\n  flow: { kind: graph, default: "+def+", sets: r.graph }\n", docNodes+"  - { graph: voluspa/strict, id: r }\n")
}

func TestAGraphParameterCannotDropAGate(t *testing.T) {
	lib := voluspaOf(
		gates("strict", "", "design", "plan"),
		gates("lax", "", "design"),
		gates("wider", "", "plan", "feature", "design"),
		gates("twice", "", "design", "plan", "design"),
		graphOf("wrapped", "inputs: [spec]\n", "  - { graph: voluspa/lax, id: in }\n"),
		graphOf("wrapped-strict", "inputs: [spec]\n", "  - { graph: voluspa/strict, id: in }\n"),
		picks("product", "voluspa/strict"),
		picks("product-twice", "voluspa/twice"),
		picks("loops-back", "voluspa/loops-back"),
		graphOf("pick", "inputs: [spec]\nparams:\n  flow: { kind: graph, default: voluspa/strict, sets: s.graph }\n", "  - { graph: voluspa/strict, id: s }\n"),
		graphOf("outer", "", docNodes+"  - { graph: voluspa/pick, id: p, with: { flow: voluspa/lax } }\n"),
	)
	trees := map[string]tree{"jormungandr": jormungandr, "voluspa": lib}
	resolve := func(graph, flow string) (*Resolved, error) {
		req := request(graph, trees)
		if flow != "" {
			req.Run = map[string]string{"flow": flow}
		}
		res, err := Resolve(req)
		if err == nil {
			checkFlat(t, res)
		}
		return res, err
	}

	res, err := resolve("voluspa/product", "")
	if err != nil {
		t.Fatalf("the default: %v", err)
	}
	wantParams(t, "the default", paramsAt(t, res), p("flow", "voluspa/strict", "graph"))
	// A graph that holds every gate of the default, and more, is taken, as is one that holds them through an include.
	for _, flow := range []string{"voluspa/wider", "voluspa/wrapped-strict"} {
		res, err := resolve("voluspa/product", flow)
		if err != nil {
			t.Errorf("flow %s: %v", flow, err)
			continue
		}
		wantParams(t, flow, paramsAt(t, res), p("flow", flow, "run"))
		from := false
		for _, src := range res.Record.Sources {
			from = from || len(src) > 1 && src[1] == flow
		}
		if !from {
			t.Errorf("flow %s: no node comes from it: %v", flow, res.Record.Sources)
		}
	}
	// One that lacks a gate is refused, counted on the resolved graph: an include's gates count.
	_, err = resolve("voluspa/product", "voluspa/lax")
	wantErr(t, "a graph that lacks a gate", err, "parameter flow of graph voluspa/product, its value from the run",
		"voluspa/lax holds fewer approval points than voluspa/strict: it lacks plan")
	_, err = resolve("voluspa/product", "voluspa/wrapped")
	wantErr(t, "a graph whose include lacks a gate", err, "voluspa/wrapped holds fewer approval points than voluspa/strict: it lacks plan")
	// Gates are counted by approval point: two of one need two.
	_, err = resolve("voluspa/product-twice", "voluspa/strict")
	wantErr(t, "one design gate for two", err, "voluspa/strict holds fewer approval points than voluspa/twice: it lacks design")
	// A graph parameter of an included graph keeps its gates too, whatever layer sets it.
	_, err = resolve("voluspa/outer", "")
	wantErr(t, "a with that drops a gate", err, "parameter flow of graph voluspa/pick, its value from the graph",
		"voluspa/lax holds fewer approval points than voluspa/strict: it lacks plan")
	// A default that includes the graph itself is a cycle, refused, not resolved for ever.
	_, err = resolve("voluspa/loops-back", "voluspa/strict")
	wantErr(t, "a default that is the graph itself", err, "an include cycle: voluspa/loops-back -> voluspa/loops-back")
	_, err = resolve("voluspa/loops-back", "")
	wantErr(t, "a default that is the graph itself, used", err, "an include cycle: voluspa/loops-back -> voluspa/loops-back")
}

func TestReviewersSetByAParameterTakeTheirStepsNames(t *testing.T) {
	lean := jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"],
		"reviewers:\n  - { id: spec, step: jormungandr/spec-compliance }\n  - { id: quality, step: jormungandr/quality }\n",
		"", 1) + "  reviewers: { kind: steps, default: [jormungandr/quality, jormungandr/spec-compliance], sets: reviewers }\n" +
		"  strict: { kind: switch, default: false, sets: switches.strict-scope }\n"})
	top := graphOf("reviewed", `params:
  reviewers: { kind: steps, default: [jormungandr/spec-compliance], sets: tasks.implement.reviewers }
  strict: { kind: switch, default: false, sets: tasks.implement.strict }
`, software)
	trees := map[string]tree{"jormungandr": lean, "voluspa": voluspaOf(top)}
	reviewers := func(res *Resolved) []string {
		var ids []string
		for _, r := range byID(t, res.Flat, "implement").Reviewers {
			ids = append(ids, r.ID+" "+strings.TrimSuffix(strings.TrimPrefix(r.Prompt, "parts/jormungandr/steps/"), "/prompt.md"))
		}
		return ids
	}
	req := request("voluspa/reviewed", trees)
	req.Switches = []string{"strict-scope"}
	res := mustResolve(t, req)
	if got := reviewers(res); !equal(got, []string{"spec-compliance spec-compliance"}) {
		t.Errorf("the graph's default: reviewers %v", got)
	}
	wantParams(t, "the defaults", paramsAt(t, res),
		p("plan.turns", 25, "part"), p("reviewers", []string{"jormungandr/spec-compliance"}, "graph"), p("strict", false, "graph"),
		p("tasks.implement.attempts", 4, "part"), p("tasks.implement.reviewers", []string{"jormungandr/spec-compliance"}, "graph"),
		p("tasks.implement.strict", false, "graph"))

	// --set gives the steps as text, each trimmed; the ids are the part names, in the order given.
	req.Run = map[string]string{"reviewers": " jormungandr/quality , jormungandr/spec-compliance", "strict": "true"}
	res = mustResolve(t, req)
	if got := reviewers(res); !equal(got, []string{"quality quality", "spec-compliance spec-compliance"}) {
		t.Errorf("--set reviewers: reviewers %v", got)
	}
	wantParams(t, "--set", paramsAt(t, res),
		p("plan.turns", 25, "part"), p("reviewers", []string{"jormungandr/quality", "jormungandr/spec-compliance"}, "run"),
		p("strict", true, "run"), p("tasks.implement.attempts", 4, "part"), p("tasks.implement.quality.turns", 12, "part"),
		p("tasks.implement.reviewers", []string{"jormungandr/quality", "jormungandr/spec-compliance"}, "run"),
		p("tasks.implement.strict", true, "run"))
	req.Run = nil
	req.Factory = map[string]any{"reviewers": []any{"jormungandr/quality"}}
	if got := reviewers(mustResolve(t, req)); !equal(got, []string{"quality quality"}) {
		t.Errorf("factory.yaml reviewers: reviewers %v", got)
	}
	req.Factory = nil

	// Reviewers whose ids would collide, more than a loop may have, or an empty reference, are refused.
	six := "jormungandr/a, jormungandr/b, jormungandr/c, jormungandr/d, jormungandr/e, jormungandr/f"
	for _, c := range []struct{ name, value, want string }{
		{"two steps of one part name", "jormungandr/quality,jormungandr/quality", "parameter reviewers of loop jormungandr/implement, its value from the run holds the part quality twice, so their ids would collide"},
		{"six steps", six, "parameter reviewers of loop jormungandr/implement, its value from the run holds 6 steps, above 5"},
		{"an empty reference", "jormungandr/quality,,jormungandr/spec-compliance", "parameter reviewers of graph voluspa/reviewed, its value from the run: item 2 of the list is empty"},
	} {
		req.Run = map[string]string{"reviewers": c.value}
		_, err := Resolve(req)
		wantErr(t, c.name, err, c.want)
	}

	// A switch is one the engine offers: none in this slice, so a loop that names one is refused.
	req.Run = nil
	req.Switches = nil
	_, err := Resolve(req)
	wantErr(t, "a switch the engine does not offer", err, "loop jormungandr/implement", "the switch strict-scope is not one the engine offers (it offers: none)")
	req.Switches = []string{"strict-scope"}
	req.Run = map[string]string{"strict": "maybe"}
	_, err = Resolve(req)
	wantErr(t, "a switch neither true nor false", err, "parameter strict of graph voluspa/reviewed, its value from the run", "not true or false")
}

// A path goes through an include with no id: its nodes keep their ids (spec §3.6), so a sets names them as if they
// were inline (ruling P17), and the record's path for them is that same sets path.
func TestAPathNamesTheNodesOfAnIncludeWithNoID(t *testing.T) {
	steps := uiSteps.with(tree{"steps/ui-outline/step.yaml": strings.Replace(uiSteps["steps/ui-outline/step.yaml"], "max_turns: 25\n", "", 1) +
		"params:\n  turns: { kind: count, default: 25, min: 1, max: 50, sets: max_turns }\n"})
	unset := uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "    parallel: 1\n", "", 1)})
	// wrap includes ui-design with no id, and is included with no id itself: the path still names its nodes.
	wrap := graphOf("wrap", "inputs: [spec]\n", "  - graph: voluspa/ui-design\n")
	top := func(params, use string) tree {
		return graphOf("product", "params:\n"+params, docNodes+use)
	}
	const both = "  par: { kind: count, default: 3, min: 1, max: 4, sets: ui-design.parallel }\n" +
		"  outline-turns: { kind: count, default: 30, min: 1, max: 50, sets: ui-outline.turns }\n"
	for _, use := range []string{"  - graph: voluspa/ui-design\n", "  - graph: voluspa/wrap\n"} {
		trees := map[string]tree{"jormungandr": steps, "voluspa": voluspaOf(top(both, use), unset, wrap)}
		res := mustResolve(t, request("voluspa/product", trees))
		if n := byID(t, res.Flat, "ui-design"); n.Parallel != 3 {
			t.Errorf("%s: ui-design's parallel = %d, want 3", use, n.Parallel)
		}
		if n := byID(t, res.Flat, "ui-outline"); n.MaxTurns != 30 {
			t.Errorf("%s: ui-outline's max_turns = %d, want 30", use, n.MaxTurns)
		}
		wantParams(t, use, paramsAt(t, res), p("outline-turns", 30, "graph"), p("par", 3, "graph"), p("ui-outline.turns", 30, "graph"))
		req := request("voluspa/product", trees)
		req.Run = map[string]string{"outline-turns": "41"}
		res = mustResolve(t, req)
		if n := byID(t, res.Flat, "ui-outline"); n.MaxTurns != 41 {
			t.Errorf("%s: --set outline-turns=41: ui-outline's max_turns = %d", use, n.MaxTurns)
		}
		wantParams(t, use+" --set", paramsAt(t, res), p("outline-turns", 41, "run"), p("par", 3, "graph"), p("ui-outline.turns", 41, "run"))
	}

	// What the part writes stays fixed, a field is set once, and a name that is no node of the include is refused.
	trees := map[string]tree{"jormungandr": steps, "voluspa": voluspaOf(top(both, "  - graph: voluspa/ui-design\n"), uiDesign)}
	_, err := Resolve(request("voluspa/product", trees))
	wantErr(t, "a field the included part writes", err, "parameter par of graph voluspa/product sets ui-design.parallel", "node ui-design writes parallel", "never both")
	exposes := unset.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(unset["graphs/ui-design/graph.yaml"], "outputs: [ui-design]\n",
		"outputs: [ui-design]\nparams:\n  width: { kind: count, default: 2, min: 1, max: 4, sets: ui-design.parallel }\n", 1)})
	trees = map[string]tree{"jormungandr": steps, "voluspa": voluspaOf(top(both, "  - graph: voluspa/ui-design\n"), exposes)}
	_, err = Resolve(request("voluspa/product", trees))
	wantErr(t, "set from both sides of an include with no id", err, "parameter par of graph voluspa/product sets ui-design.parallel",
		"parameter width of graph voluspa/ui-design sets ui-design.parallel", "set twice")
	trees = map[string]tree{"jormungandr": steps, "voluspa": voluspaOf(top("  x: { kind: count, default: 3, min: 1, max: 9, sets: ui-nothing.max_turns }\n", "  - graph: voluspa/ui-design\n"), unset)}
	_, err = Resolve(request("voluspa/product", trees))
	wantErr(t, "no node of the include", err, "parameter x of graph voluspa/product sets ui-nothing.max_turns", "no node ui-nothing")

	// Two parameters at one record path stay refused: a graph included with no id adds its parameters at its use's
	// path.
	trees = map[string]tree{"jormungandr": steps, "voluspa": voluspaOf(top("  width: { kind: count, default: 2, min: 1, max: 50, sets: ui-outline.turns }\n", "  - graph: voluspa/ui-design\n"), exposes)}
	_, err = Resolve(request("voluspa/product", trees))
	wantErr(t, "two parameters at one path", err, "parameter width of graph voluspa/product and parameter width of graph voluspa/ui-design are both at the path width", "give one of the uses an id")
}

// Each field of spec §3.5's graph list, which schema holds, names the kinds of node that hold it here, and no other.
func TestEveryGraphFieldNamesTheNodesThatHoldIt(t *testing.T) {
	if got := slices.Sorted(maps.Keys(fieldNodes)); !slices.Equal(got, schema.GraphSetFields()) {
		t.Errorf("fieldNodes holds %v; schema's graph list is %v", got, schema.GraphSetFields())
	}
}

// capped is jormungandr with the quality reviewer's cap a parameter of its step, as every step exposes it (the change
// "a step's turn cap is a parameter").
var capped = jormungandr.with(tree{"steps/quality/step.yaml": strings.Replace(jormungandr["steps/quality/step.yaml"],
	"  turns: { kind: count, default: 12, min: 1, max: 40, sets: max_turns }\n",
	"  turns: { kind: count, default: 30, min: 1, max: 200, sets: max_turns }\n", 1)})

// cappedLean is capped with the loop's reviewers a parameter of kind steps: quality and spec-compliance by default.
var cappedLean = capped.with(tree{"loops/implement/loop.yaml": strings.Replace(capped["loops/implement/loop.yaml"],
	"reviewers:\n  - { id: spec, step: jormungandr/spec-compliance }\n  - { id: quality, step: jormungandr/quality }\n",
	"", 1) + "  reviewers: { kind: steps, default: [jormungandr/quality, jormungandr/spec-compliance], sets: reviewers }\n"})

// qualityTurns is a graph parameter that reaches the quality reviewer of the loop the foreach tasks runs.
const qualityTurns = "  quality-turns: { kind: count, default: 45, min: 1, max: 200, sets: tasks.implement.quality.turns }\n"

// reviewerCap returns the max_turns of the reviewer id of the loop node implement, and false when it holds none.
func reviewerCap(t *testing.T, res *Resolved, id string) (int, bool) {
	t.Helper()
	for _, r := range byID(t, res.Flat, "implement").Reviewers {
		if r.ID == id {
			return r.MaxTurns, true
		}
	}
	return 0, false
}

// A graph parameter's path may go on past a use of a loop to one of its reviewers, then a parameter of that
// reviewer's step (the change's delta, spec §3.5): tasks.implement.quality.turns.
func TestAGraphParameterReachesALoopsReviewer(t *testing.T) {
	trees := map[string]tree{"jormungandr": capped, "voluspa": voluspaOf(graphOf("capped", "params:\n"+qualityTurns, software))}
	for _, c := range []struct {
		name    string
		run     map[string]string
		factory map[string]any
		want    int
		layer   string
	}{
		{"the graph parameter's default", nil, nil, 45, "graph"},
		{"--set", map[string]string{"quality-turns": "50"}, map[string]any{"quality-turns": 60}, 50, "run"},
		{"factory.yaml", nil, map[string]any{"quality-turns": 60}, 60, "factory"},
	} {
		req := request("voluspa/capped", trees)
		req.Run, req.Factory = c.run, c.factory
		res := mustResolve(t, req)
		if got, _ := reviewerCap(t, res, "quality"); got != c.want {
			t.Errorf("%s: quality's max_turns = %d, want %d", c.name, got, c.want)
		}
		if got, _ := reviewerCap(t, res, "spec"); got != 20 {
			t.Errorf("%s: spec's max_turns = %d, want its written 20", c.name, got)
		}
		wantParams(t, c.name, paramsAt(t, res),
			p("plan.turns", 25, "part"), p("quality-turns", c.want, c.layer), p("tasks.implement.attempts", 4, "part"),
			p("tasks.implement.quality.turns", c.want, c.layer))
	}

	// The loop's reviewers are a parameter: a run's reviewers value may remove the one a path names. A value from the
	// graph is then skipped, and recorded only as the graph parameter's own; one the operator gave is refused.
	lean := graphOf("capped", "params:\n"+qualityTurns+
		"  reviewers: { kind: steps, default: [jormungandr/quality, jormungandr/spec-compliance], sets: tasks.implement.reviewers }\n", software)
	trees = map[string]tree{"jormungandr": cappedLean, "voluspa": voluspaOf(lean)}
	req := request("voluspa/capped", trees)
	req.Run = map[string]string{"reviewers": "jormungandr/quality", "quality-turns": "70"}
	if got, _ := reviewerCap(t, mustResolve(t, req), "quality"); got != 70 {
		t.Errorf("a run that keeps quality: its max_turns = %d, want 70", got)
	}
	req.Run = map[string]string{"reviewers": "jormungandr/spec-compliance"}
	res := mustResolve(t, req)
	if _, ok := reviewerCap(t, res, "quality"); ok {
		t.Errorf("a run without quality: the loop still holds it")
	}
	wantParams(t, "a run without quality", paramsAt(t, res),
		p("plan.turns", 25, "part"), p("quality-turns", 45, "graph"), p("reviewers", []string{"jormungandr/spec-compliance"}, "run"),
		p("tasks.implement.attempts", 4, "part"), p("tasks.implement.reviewers", []string{"jormungandr/spec-compliance"}, "run"))
	req.Run["quality-turns"] = "50"
	_, err := Resolve(req)
	wantErr(t, "--set of a reviewer the run removed", err,
		"--set quality-turns: the loop tasks.implement has no reviewer quality in this run (its reviewers: spec-compliance)")
	req.Run = map[string]string{"reviewers": "jormungandr/spec-compliance"}
	req.Factory = map[string]any{"quality-turns": 50}
	_, err = Resolve(req)
	wantErr(t, "factory.yaml of a reviewer the run removed", err,
		"factory.yaml params quality-turns: the loop tasks.implement has no reviewer quality in this run (its reviewers: spec-compliance)")

	// Through an include: the operator's name is the top graph's parameter, and the loop is named by its path.
	build := graphOf("build", "inputs: [spec, design]\nparams:\n"+
		"  q: { kind: count, default: 33, min: 1, max: 200, sets: tasks.implement.quality.turns }\n"+
		"  revs: { kind: steps, default: [jormungandr/quality, jormungandr/spec-compliance], sets: tasks.implement.reviewers }\n",
		`  - id: plan
    step: jormungandr/plan
  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }
  - { id: plan-gate, kind: gate, gate: plan, reruns: plan }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: implement
        loop: jormungandr/implement
      - { id: land, kind: merge, realm: leaf, back_to: implement }
`)
	outer := graphOf("outer", "params:\n"+
		"  qt: { kind: count, default: 44, min: 1, max: 200, sets: b.q }\n"+
		"  only: { kind: steps, default: [jormungandr/quality, jormungandr/spec-compliance], sets: b.revs }\n",
		docNodes+"  - { graph: voluspa/build, id: b }\n")
	trees = map[string]tree{"jormungandr": cappedLean, "voluspa": voluspaOf(outer, build)}
	req = request("voluspa/outer", trees)
	res = mustResolve(t, req)
	if got := byID(t, res.Flat, "b--implement").Reviewers; len(got) != 2 || got[0].ID != "quality" || got[0].MaxTurns != 44 {
		t.Errorf("through an include: reviewers %+v; want quality at 44", got)
	}
	req.Run = map[string]string{"only": "jormungandr/spec-compliance", "qt": "50"}
	_, err = Resolve(req)
	wantErr(t, "--set through an include", err,
		"--set qt: the loop b.tasks.implement has no reviewer quality in this run (its reviewers: spec-compliance)")

	// A path to an id that is none of the loop's own reviewers is refused, whatever gave the value; a path to a
	// parameter the reviewer's step does not declare, or of another kind, is refused as for a use.
	// Each case declares the parameters decl, of which x sets set; run is what --set gives.
	refused := []struct {
		name, lib, decl, set, want string
		run                        map[string]string
	}{
		{"a reviewer the written loop never had", "capped", "  x: { kind: count, default: 3, min: 1, max: 9, sets: tasks.implement.simplicity.turns }\n", "tasks.implement.simplicity.turns",
			"the loop tasks.implement has no reviewer simplicity (its reviewers: quality, spec)", nil},
		// An operator's value to an id the loop never had is a typo, not a reviewer the run removed.
		{"--set to a reviewer the written loop never had", "capped", "  x: { kind: count, default: 3, min: 1, max: 9, sets: tasks.implement.simplicity.turns }\n", "tasks.implement.simplicity.turns",
			"the loop tasks.implement has no reviewer simplicity (its reviewers: quality, spec)", map[string]string{"x": "5"}},
		{"a reviewer the parameter's default never had", "lean", "  x: { kind: count, default: 3, min: 1, max: 9, sets: tasks.implement.spec.turns }\n", "tasks.implement.spec.turns",
			"the loop tasks.implement has no reviewer spec (its reviewers: quality, spec-compliance)", nil},
		{"an undeclared parameter of a reviewer's step", "capped", "  x: { kind: count, default: 3, min: 1, max: 9, sets: tasks.implement.spec.turns }\n", "tasks.implement.spec.turns",
			"step jormungandr/spec-compliance declares no parameter turns (its parameters: none)", nil},
		{"a kind that does not fit a reviewer's parameter", "capped", "  x: { kind: tokens, default: 3, sets: tasks.implement.quality.turns }\n", "tasks.implement.quality.turns",
			"parameter turns of step jormungandr/quality is a count: a tokens parameter cannot set it", nil},
		{"a path below a reviewer", "capped", "  x: { kind: count, default: 3, min: 1, max: 9, sets: tasks.implement.quality.inner.turns }\n", "tasks.implement.quality.inner.turns",
			"node implement is a use of loop jormungandr/implement, which holds no nodes: past it, a path names one of its reviewers, then a parameter of that reviewer's step", nil},
		{"a reviewer's parameter set twice", "capped", qualityTurns + "  x: { kind: count, default: 3, min: 1, max: 9, sets: tasks.implement.quality.turns }\n", "tasks.implement.quality.turns",
			"turns of node quality is set twice", nil},
	}
	for _, c := range refused {
		lib := map[string]tree{"capped": capped, "lean": cappedLean}[c.lib]
		req := request("voluspa/capped", map[string]tree{"jormungandr": lib, "voluspa": voluspaOf(graphOf("capped", "params:\n"+c.decl, software))})
		req.Run = c.run
		_, err := Resolve(req)
		wantErr(t, c.name, err, "parameter x of graph voluspa/capped sets "+c.set, c.want)
	}
	wide := graphOf("capped", "params:\n  x: { kind: count, default: 300, min: 1, max: 900, sets: tasks.implement.quality.turns }\n", software)
	_, err = Resolve(request("voluspa/capped", map[string]tree{"jormungandr": capped, "voluspa": voluspaOf(wide)}))
	wantErr(t, "a value outside the reviewer's bounds", err, "node implement (loop jormungandr/implement): reviewer quality",
		"parameter turns of step jormungandr/quality, its value from the graph")
}
