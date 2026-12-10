package process

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

// uiSteps is jormungandr with the steps of a UI design: an outline, and one screen of it.
var uiSteps = jormungandr.with(tree{
	"steps/ui-outline/step.yaml": `name: ui-outline
version: 1.0.0
role: planner
prompt: prompt.md
scratch: true
when: ui-realm
input: [spec, design_input, rejection, date]
output: ygg.ui-outline/v1
max_turns: 25
`,
	"steps/ui-outline/prompt.md": "Outline the screens the `spec` needs, from the `design_input`.\n",
	"steps/ui-screen/step.yaml": `name: ui-screen
version: 1.0.0
role: designer
prompt: prompt.md
scratch: true
input: [ui-outline, ui-recipes, rejection]
output: ygg.ui-screen/v1
`,
	"steps/ui-screen/prompt.md": "Draw one screen of the `ui-outline`, with the `ui-recipes`.\n",
})

// uiDesign is a graph part like Voluspa's ui-design: an outline step, an inline agent, a fanout with a step in its
// body, an inline gate and a publish. It reads the spec, and gives the assembled design.
var uiDesign = tree{
	"graphs/ui-design/graph.yaml": "name: ui-design\nversion: 1.0.0\nschema: 3\nserves: [midgard-react]\ndesign_input: true\n" +
		"inputs: [spec]\noutputs: [ui-design]\nnodes:\n" + `  - id: ui-outline
    step: jormungandr/ui-outline
  - { id: ui-recipes, kind: agent, role: planner, prompt: prompts/ui-recipes.md, scratch: true, input: [spec, ui-outline, rejection], output: ygg.ui-recipes/v1 }
  - id: ui-design
    kind: fanout
    over: ui-outline
    assemble: ygg.ui/v1
    parallel: 1
    nodes:
      - id: ui-screen
        step: jormungandr/ui-screen
  - { id: ui-gate, kind: gate, gate: ui, reruns: ui-outline }
  - { id: ui-docs, kind: publish, from: ui-design, to: docs }
`,
	"graphs/ui-design/prompts/ui-recipes.md": "Write the recipes of the components the `ui-outline` names, for the `spec`.\n",
}

// graphOf is the files of a graph part of voluspa, named name, with head (after the common head) and nodes, and the
// prompts of docNodes and of a plan.
func graphOf(name, head, nodes string) tree {
	dir := "graphs/" + name + "/"
	return tree{
		dir + "graph.yaml":        "name: " + name + "\n" + graphHead + head + "nodes:\n" + nodes,
		dir + "prompts/design.md": "Design from the `brief`.\n",
		dir + "prompts/spec.md":   "Specify the `design`.\n",
		dir + "prompts/plan.md":   "Plan the work from the `spec`.\n",
	}
}

// voluspaOf is the voluspa library holding the graph parts given.
func voluspaOf(parts ...tree) tree {
	out := tree{"library.yaml": "name: voluspa\nlevels: [graphs]\n"}
	for _, p := range parts {
		out = out.with(p)
	}
	return out
}

// planReads is an inline plan that reads the spec and the nodes given.
func planReads(more string) string {
	return "  - { id: plan, kind: agent, role: planner, prompt: prompts/plan.md, scratch: true, input: [spec, " + more + ", rejection], output: ygg.plan/v1 }\n"
}

// namesOf gives the names a session's prompt uses for its inputs, as Odin heads them.
func namesOf(input []string, name func(string) string) []string {
	out := make([]string, len(input))
	for i, id := range input {
		out[i] = name(id)
	}
	return out
}

// flatIDs lists the ids of the nodes, a body's in brackets after its node.
func flatIDs(nodes []schema.Node) string {
	var out []string
	for _, n := range nodes {
		s := n.ID
		if n.Body != nil {
			s += "[" + flatIDs(n.Body) + "]"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// byID finds a node of the flat graph, bodies included.
func byID(t *testing.T, g *schema.Graph, id string) schema.Node {
	t.Helper()
	for _, n := range g.All() {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("the flat graph has no node %s: %s", id, flatIDs(g.Nodes))
	return schema.Node{}
}

func TestAnIncludeWithoutAnIDKeepsItsIDs(t *testing.T) {
	product := graphOf("product", "", docNodes+"  - graph: voluspa/ui-design\n"+planReads("ui-design"))
	trees := map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(product, uiDesign)}
	res := mustResolve(t, request("voluspa/product", trees))

	want := "design design-gate spec ui-outline ui-recipes ui-design[ui-screen] ui-gate ui-docs plan"
	if got := flatIDs(res.Flat.Nodes); got != want {
		t.Errorf("ids = %s\nwant %s", got, want)
	}
	for _, n := range res.Flat.All() {
		if n.InputNames != nil {
			t.Errorf("node %s writes input_names %v: no id differs from its name", n.ID, n.InputNames)
		}
	}
	if strings.Contains(string(res.FlatYAML), "input_names") {
		t.Errorf("FlatYAML writes input_names:\n%s", res.FlatYAML)
	}
	if n := byID(t, res.Flat, "ui-recipes"); !equal(n.Input, []string{"spec", "ui-outline", "rejection"}) || n.Prompt != "parts/voluspa/graphs/ui-design/prompts/ui-recipes.md" {
		t.Errorf("ui-recipes: input %v prompt %s", n.Input, n.Prompt)
	}
	if n := byID(t, res.Flat, "ui-design"); n.Over != "ui-outline" {
		t.Errorf("ui-design over %q", n.Over)
	}
	if n := byID(t, res.Flat, "ui-gate"); n.Reruns != "ui-outline" {
		t.Errorf("ui-gate reruns %q", n.Reruns)
	}
	if n := byID(t, res.Flat, "plan"); !equal(n.Input, []string{"spec", "ui-design", "rejection"}) {
		t.Errorf("plan reads %v", n.Input)
	}
	if !res.DesignInput {
		t.Errorf("DesignInput is false: a graph that includes one with design_input has it too")
	}
	var refs []string
	for _, p := range res.Record.Parts {
		refs = append(refs, p.Ref+" "+string(p.Level))
	}
	wantRefs := []string{"jormungandr/ui-outline steps", "jormungandr/ui-screen steps", "voluspa/product graphs", "voluspa/ui-design graphs"}
	if !equal(refs, wantRefs) {
		t.Errorf("Record.Parts = %v\nwant %v", refs, wantRefs)
	}
	if got := res.Record.Parts[3]; got.Version != "1.0.0" || got.SHA256 != hashOf(t, trees["voluspa"], "graphs/ui-design") || got.Commit != commitOf("voluspa") {
		t.Errorf("the included part's record: %+v", got)
	}

	// Two includes with no id give two nodes of one id: refused, naming both sources.
	twice := graphOf("product", "", docNodes+"  - graph: voluspa/ui-design\n  - graph: voluspa/ui-design\n")
	_, err := Resolve(request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(twice, uiDesign)}))
	const outlineSrc = "step jormungandr/ui-outline, used as node ui-outline of graph voluspa/ui-design, included by graph voluspa/product (voluspa/product > voluspa/ui-design > jormungandr/ui-outline)"
	wantErr(t, "two includes with no id", err, "graph voluspa/product", "two nodes resolve to the id ui-outline",
		"one comes from "+outlineSrc+", the other from "+outlineSrc+";", "give each use an id")

	// An inline node of the including graph with the id of an included node: refused, naming both.
	clash := graphOf("product", "", docNodes+"  - graph: voluspa/ui-design\n"+
		"  - { id: ui-gate, kind: gate, gate: plan, reruns: spec }\n")
	_, err = Resolve(request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(clash, uiDesign)}))
	wantErr(t, "an inline node with an included node's id", err, "two nodes resolve to the id ui-gate",
		"one comes from graph voluspa/ui-design, included by graph voluspa/product (voluspa/product > voluspa/ui-design)",
		"the other from graph voluspa/product (voluspa/product)")
}

func TestAnIncludeWithAnIDPrefixesItsNodesAndKeepsTheirPrompts(t *testing.T) {
	const requirements = "  - { id: requirements, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [design, rejection], output: ygg.spec/v1 }\n"
	twice := graphOf("product", "", docNodes+requirements+
		"  - id: a\n    graph: voluspa/ui-design\n"+
		"  - id: b\n    graph: voluspa/ui-design\n    bind: { spec: requirements }\n"+
		planReads("a--ui-design, b--ui-design"))
	trees := map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(twice, uiDesign)}
	res := mustResolve(t, request("voluspa/product", trees))

	want := "design design-gate spec requirements a--ui-outline a--ui-recipes a--ui-design[a--ui-screen] a--ui-gate a--ui-docs " +
		"b--ui-outline b--ui-recipes b--ui-design[b--ui-screen] b--ui-gate b--ui-docs plan"
	if got := flatIDs(res.Flat.Nodes); got != want {
		t.Errorf("ids = %s\nwant %s", got, want)
	}
	checks := []struct {
		id    string
		input []string
		names map[string]string
	}{
		{"a--ui-outline", []string{"spec", "design_input", "rejection", "date"}, nil},
		{"a--ui-recipes", []string{"spec", "a--ui-outline", "rejection"}, map[string]string{"a--ui-outline": "ui-outline"}},
		{"a--ui-screen", []string{"a--ui-outline", "a--ui-recipes", "rejection"}, map[string]string{"a--ui-outline": "ui-outline", "a--ui-recipes": "ui-recipes"}},
		{"b--ui-outline", []string{"requirements", "design_input", "rejection", "date"}, map[string]string{"requirements": "spec"}},
		{"b--ui-recipes", []string{"requirements", "b--ui-outline", "rejection"}, map[string]string{"requirements": "spec", "b--ui-outline": "ui-outline"}},
		{"b--ui-screen", []string{"b--ui-outline", "b--ui-recipes", "rejection"}, map[string]string{"b--ui-outline": "ui-outline", "b--ui-recipes": "ui-recipes"}},
		{"plan", []string{"spec", "a--ui-design", "b--ui-design", "rejection"}, nil},
	}
	for _, c := range checks {
		if n := byID(t, res.Flat, c.id); !equal(n.Input, c.input) || !equal(n.InputNames, c.names) {
			t.Errorf("%s: input %v input_names %v\nwant %v %v", c.id, n.Input, n.InputNames, c.input, c.names)
		}
	}
	for _, x := range []string{"a", "b"} {
		if n := byID(t, res.Flat, x+"--ui-design"); n.Over != x+"--ui-outline" {
			t.Errorf("%s--ui-design over %q", x, n.Over)
		}
		if n := byID(t, res.Flat, x+"--ui-gate"); n.Reruns != x+"--ui-outline" {
			t.Errorf("%s--ui-gate reruns %q", x, n.Reruns)
		}
		if n := byID(t, res.Flat, x+"--ui-docs"); n.From != x+"--ui-design" {
			t.Errorf("%s--ui-docs from %q", x, n.From)
		}
	}

	// The prompts are the include's with no id, byte for byte, and each session names its inputs as there.
	plain := graphOf("product", "", docNodes+"  - graph: voluspa/ui-design\n"+planReads("ui-design"))
	alone := mustResolve(t, request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(plain, uiDesign)}))
	for _, id := range []string{"ui-outline", "ui-recipes", "ui-screen"} {
		them := byID(t, alone.Flat, id)
		for _, x := range []string{"a", "b"} {
			n := byID(t, res.Flat, x+"--"+id)
			if n.Prompt != them.Prompt || string(res.Files[n.Prompt]) != string(alone.Files[them.Prompt]) {
				t.Errorf("%s--%s: prompt %s, want %s with the same bytes", x, id, n.Prompt, them.Prompt)
			}
			if got, want := namesOf(n.Input, n.InputName), namesOf(them.Input, them.InputName); !equal(got, want) {
				t.Errorf("%s--%s names its inputs %v, want %v", x, id, got, want)
			}
		}
	}
	for path, src := range map[string]string{
		"parts/voluspa/graphs/ui-design/prompts/ui-recipes.md": uiDesign["graphs/ui-design/prompts/ui-recipes.md"],
		"parts/jormungandr/steps/ui-outline/prompt.md":         uiSteps["steps/ui-outline/prompt.md"],
		"parts/jormungandr/steps/ui-screen/prompt.md":          uiSteps["steps/ui-screen/prompt.md"],
	} {
		if string(res.Files[path]) != src {
			t.Errorf("Files[%s] = %q, want the part's bytes %q", path, res.Files[path], src)
		}
	}
	// One part included twice is recorded once.
	n := 0
	for _, p := range res.Record.Parts {
		if p.Ref == "voluspa/ui-design" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("voluspa/ui-design is recorded %d times: %+v", n, res.Record.Parts)
	}

	t.Run("every id field", func(t *testing.T) {
		// stages uses every field of a node that names a node: input and input_names, reviews, reruns (written and
		// not), deviation_from, from (publish, tasks; an init's is a file), back_to, over (a fanout's; a foreach's is
		// tasks), a body, and a loop's reviewers. Included with an id, each must name the prefixed node: a field left
		// as written names no node of the flat graph, and ParseGraph refuses it.
		stages := tree{
			"graphs/stages/graph.yaml": "name: stages\n" + graphHead + "outputs: [plan]\nnodes:\n" + `  - { id: draft, kind: agent, role: planner, prompt: prompts/draft.md, scratch: true, input: [brief, rejection, date], output: ygg.design/v1 }
  - { id: draft-gate, kind: gate, gate: design }
  - { id: spec, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [draft, brief, rejection, refusal], input_names: {draft: design}, output: ygg.spec/v1 }
  - { id: conformance, kind: agent, role: reviewer, prompt: prompts/conformance.md, scratch: true, reviews: spec, input: [spec, draft], output: ygg.conformance/v1 }
  - { id: spec-gate, kind: gate, gate: spec, reruns: spec, deviation_from: conformance }
  - { id: spec-docs, kind: publish, from: spec, to: docs }
  - { id: outline, kind: agent, role: planner, prompt: prompts/outline.md, scratch: true, input: [spec, rejection], output: ygg.ui-outline/v1 }
  - id: designs
    kind: fanout
    over: outline
    assemble: ygg.ui/v1
    render: skip
    reviews: 0
    nodes:
      - { id: screen, kind: agent, role: designer, prompt: prompts/screen.md, scratch: true, input: [outline, rejection], output: ygg.ui-screen/v1 }
      - { id: review, kind: agent, role: design-reviewer, prompt: prompts/review.md, scratch: true, input: [outline, screen], output: ygg.ui-review/v1 }
  - { id: plan, kind: agent, role: planner, prompt: prompts/plan.md, scratch: true, input: [spec, designs, rejection, refusal], output: ygg.plan/v1 }
  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml, back_to: plan }
  - { id: leaves, kind: init, from: docs/leaves.yaml }
  - { id: plan-gate, kind: gate, gate: plan }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: build
        kind: loop
        realm: leaf
        role: implementer
        input: [task, designs, open_findings, check_results, rejection, refusal]
        output: ygg.implement/v1
        reviewers:
          - { id: style, role: reviewer, prompt: prompts/style.md, input: [task, change, designs], output: ygg.review/v1 }
      - { id: land, kind: merge, realm: leaf, back_to: build }
`,
			"graphs/stages/prompts/draft.md":       "Draft from the `brief`.\n",
			"graphs/stages/prompts/spec.md":        "Specify the `design`.\n",
			"graphs/stages/prompts/conformance.md": "Check the `spec` against the `draft`.\n",
			"graphs/stages/prompts/outline.md":     "Outline the `spec`.\n",
			"graphs/stages/prompts/screen.md":      "Draw a screen of the `outline`.\n",
			"graphs/stages/prompts/review.md":      "Review the `screen` against the `outline`.\n",
			"graphs/stages/prompts/plan.md":        "Plan from the `spec` and the `designs`.\n",
			"graphs/stages/prompts/style.md":       "Judge the `change` of the `task` against the `designs`.\n",
		}
		top := graphOf("top", "", "  - id: x\n    graph: voluspa/stages\n"+
			"  - { id: notes, kind: agent, role: planner, prompt: prompts/plan.md, scratch: true, input: [x--plan], input_names: {x--plan: spec}, output: ygg.design/v1 }\n")
		trees := map[string]tree{"voluspa": voluspaOf(top, stages)}
		res := mustResolve(t, request("voluspa/top", trees))

		want := "x--draft x--draft-gate x--spec x--conformance x--spec-gate x--spec-docs x--outline x--designs[x--screen x--review] " +
			"x--plan x--ready x--leaves x--plan-gate x--tasks[x--build x--land] notes"
		if got := flatIDs(res.Flat.Nodes); got != want {
			t.Errorf("ids = %s\nwant %s", got, want)
		}
		fields := []struct{ id, field, got, want string }{
			{"x--draft-gate", "reruns", byID(t, res.Flat, "x--draft-gate").Reruns, "x--draft"},
			{"x--conformance", "reviews", byID(t, res.Flat, "x--conformance").Reviews, "x--spec"},
			{"x--spec-gate", "reruns", byID(t, res.Flat, "x--spec-gate").Reruns, "x--spec"},
			{"x--spec-gate", "deviation_from", byID(t, res.Flat, "x--spec-gate").DeviationFrom, "x--conformance"},
			{"x--spec-docs", "from", byID(t, res.Flat, "x--spec-docs").From, "x--spec"},
			{"x--designs", "over", byID(t, res.Flat, "x--designs").Over, "x--outline"},
			{"x--ready", "from", byID(t, res.Flat, "x--ready").From, "x--plan"},
			{"x--ready", "back_to", byID(t, res.Flat, "x--ready").BackTo, "x--plan"},
			{"x--leaves", "from", byID(t, res.Flat, "x--leaves").From, "docs/leaves.yaml"},
			{"x--plan-gate", "reruns", byID(t, res.Flat, "x--plan-gate").Reruns, "x--plan"},
			{"x--tasks", "over", byID(t, res.Flat, "x--tasks").Over, "tasks"},
			{"x--land", "back_to", byID(t, res.Flat, "x--land").BackTo, "x--build"},
			{"x--build", "reviewer id", byID(t, res.Flat, "x--build").Reviewers[0].ID, "style"},
		}
		for _, f := range fields {
			if f.got != f.want {
				t.Errorf("%s %s = %q, want %q", f.id, f.field, f.got, f.want)
			}
		}
		spec := byID(t, res.Flat, "x--spec")
		if !equal(spec.Input, []string{"x--draft", "brief", "rejection", "refusal"}) || !equal(spec.InputNames, map[string]string{"x--draft": "design"}) {
			t.Errorf("x--spec: input %v input_names %v: the part's own input_names keeps its name", spec.Input, spec.InputNames)
		}
		conf := byID(t, res.Flat, "x--conformance")
		if !equal(conf.Input, []string{"x--spec", "x--draft"}) || !equal(conf.InputNames, map[string]string{"x--spec": "spec", "x--draft": "draft"}) {
			t.Errorf("x--conformance: input %v input_names %v", conf.Input, conf.InputNames)
		}
		build := byID(t, res.Flat, "x--build")
		if r := build.Reviewers[0]; !equal(r.Input, []string{"task", "change", "x--designs"}) || !equal(r.InputNames, map[string]string{"x--designs": "designs"}) {
			t.Errorf("x--build's reviewer: input %v input_names %v", r.Input, r.InputNames)
		}
		if got := build.SessionKey(build.Reviewers[0]); got != "x--build-style" {
			t.Errorf("the session key = %s", got)
		}
		if src := res.Record.Sources["x--build-style"]; !equal(src, []string{"voluspa/top", "voluspa/stages"}) {
			t.Errorf("Sources[x--build-style] = %v", src)
		}
		if notes := byID(t, res.Flat, "notes"); !equal(notes.Input, []string{"x--plan"}) || !equal(notes.InputNames, map[string]string{"x--plan": "spec"}) {
			t.Errorf("notes: input %v input_names %v", notes.Input, notes.InputNames)
		}
	})
}

func TestAnIncludedGraphIsReadOnlyThroughItsBoundary(t *testing.T) {
	resolve := func(top string, inc tree) error {
		_, err := Resolve(request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(graphOf("product", "", top), inc)}))
		return err
	}
	// The included graph reads its inputs, bound at the use, and the including graph its outputs, under their ids.
	bound := docNodes + "  - { id: requirements, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [design, rejection], output: ygg.spec/v1 }\n" +
		"  - id: ui\n    graph: voluspa/ui-design\n    bind: { spec: requirements }\n" + planReads("ui--ui-design")
	res := mustResolve(t, request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(graphOf("product", "", bound), uiDesign)}))
	if n := byID(t, res.Flat, "ui--ui-recipes"); !equal(n.Input, []string{"requirements", "ui--ui-outline", "rejection"}) {
		t.Errorf("ui--ui-recipes reads %v", n.Input)
	}
	if n := byID(t, res.Flat, "plan"); !equal(n.Input, []string{"spec", "ui--ui-design", "rejection"}) {
		t.Errorf("plan reads %v", n.Input)
	}

	// A step use of the including graph binds an output by its id too.
	stepBound := docNodes + "  - id: ui\n    graph: voluspa/ui-design\n" +
		"  - id: draw\n    step: jormungandr/ui-screen\n    bind: { ui-outline: spec, ui-recipes: ui--ui-design }\n"
	res = mustResolve(t, request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(graphOf("product", "", stepBound), uiDesign)}))
	if n := byID(t, res.Flat, "draw"); !equal(n.Input, []string{"spec", "ui--ui-design", "rejection"}) {
		t.Errorf("draw reads %v", n.Input)
	}

	// What leaves the include's design for another part: a node of the include that reads the including graph's
	// node, not an input; a node of the including graph that reads a node that is not an output.
	leaky := uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"],
		"input: [spec, ui-outline, rejection]", "input: [spec, ui-outline, design, rejection]", 1)})
	const fanout = "  - id: more\n    kind: fanout\n    over: ui-outline\n    assemble: ygg.ui/v1\n    nodes:\n" +
		"      - { id: more-screen, kind: agent, role: designer, prompt: prompts/plan.md, scratch: true, input: [rejection], output: ygg.ui-screen/v1 }\n"
	refused := []struct {
		name, top string
		inc       tree
		want      []string
	}{
		{"an included node reads a node of the including graph", docNodes + "  - graph: voluspa/ui-design\n", leaky,
			[]string{"graph voluspa/ui-design", "node ui-recipes", "design", "not a node before it in its scope, an input of graph voluspa/ui-design or a built-in source"}},
		{"the including graph reads a node that is no output", docNodes + "  - graph: voluspa/ui-design\n" + planReads("ui-outline"), uiDesign,
			[]string{"graph voluspa/product", "node plan", "ui-outline", "a node of graph voluspa/ui-design", "not one of its outputs"}},
		{"the including graph reads an output by its id in the part", docNodes + "  - id: ui\n    graph: voluspa/ui-design\n" + planReads("ui-design"), uiDesign,
			[]string{"graph voluspa/product", "node plan", "ui-design", "not a node before it in its scope"}},
		{"a step use reads a node that is no output", docNodes + "  - graph: voluspa/ui-design\n  - id: draw\n    step: jormungandr/ui-screen\n", uiDesign,
			[]string{"graph voluspa/product", "node draw", "ui-outline", "a node of graph voluspa/ui-design", "not one of its outputs"}},
		{"the include's input is unbound", "  - graph: voluspa/ui-design\n", uiDesign,
			[]string{"graph voluspa/product", "the use of graph voluspa/ui-design", "input name spec", "binds to no node"}},
		{"a bind of no input", docNodes + "  - graph: voluspa/ui-design\n    bind: { spec: spec, brief: design }\n", uiDesign,
			[]string{"graph voluspa/product", "the use of graph voluspa/ui-design", "bind brief", "not an input name of graph voluspa/ui-design"}},
		{"an output that is no node", docNodes + "  - graph: voluspa/ui-design\n", uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "outputs: [ui-design]", "outputs: [ui-design, ui-screen]", 1)}),
			[]string{"graph voluspa/ui-design", "output ui-screen", "not a node of its own scope"}},
		{"an input that is the id of a node", docNodes + "  - graph: voluspa/ui-design\n    bind: { spec: spec, ui-gate: design }\n", uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "inputs: [spec]", "inputs: [spec, ui-gate]", 1)}),
			[]string{"graph voluspa/ui-design", "input ui-gate", "also the id of one of its nodes"}},

		// The references that stay inside their part.
		{"reruns", docNodes + "  - graph: voluspa/ui-design\n", uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "reruns: ui-outline", "reruns: design", 1)}),
			[]string{"graph voluspa/ui-design", "node ui-gate", "reruns design", "inside the part that holds it"}},
		{"reviews", docNodes + "  - graph: voluspa/ui-design\n", uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "scratch: true, input: [spec, ui-outline, rejection]", "scratch: true, reviews: spec, input: [spec, ui-outline, rejection]", 1)}),
			[]string{"graph voluspa/ui-design", "node ui-recipes", "reviews spec", "inside the part that holds it"}},
		{"from", docNodes + "  - graph: voluspa/ui-design\n  - { id: more-docs, kind: publish, from: ui-design, to: docs }\n", uiDesign,
			[]string{"graph voluspa/product", "node more-docs", "from ui-design", "inside the part that holds it"}},
		{"over", docNodes + "  - graph: voluspa/ui-design\n" + fanout, uiDesign,
			[]string{"graph voluspa/product", "node more", "over ui-outline", "inside the part that holds it"}},
		{"deviation_from", docNodes + "  - graph: voluspa/ui-design\n  - { id: spec-gate, kind: gate, gate: spec, reruns: spec, deviation_from: ui-recipes }\n", uiDesign,
			[]string{"graph voluspa/product", "node spec-gate", "deviation_from ui-recipes", "inside the part that holds it"}},
		{"back_to", docNodes + "  - graph: voluspa/ui-design\n" + planReads("ui-design") + "  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml, back_to: ui-outline }\n", uiDesign,
			[]string{"graph voluspa/product", "node ready", "back_to ui-outline", "inside the part that holds it"}},
		{"a step use's reviews", docNodes + "  - graph: voluspa/ui-design\n  - id: reuse\n    step: jormungandr/reuse-review\n    reviews: ui-recipes\n    bind: { plan: design }\n", uiDesign,
			[]string{"graph voluspa/product", "node reuse", "reviews ui-recipes", "inside the part that holds it"}},
		{"a gate whose implicit re-run would leave the part", docNodes + "  - graph: voluspa/ui-design\n", uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"],
			"nodes:\n  - id: ui-outline", "nodes:\n  - { id: early-gate, kind: gate, gate: design }\n  - id: ui-outline", 1)}),
			[]string{"graph voluspa/ui-design", "gate early-gate", "no agent or loop node before it in its part"}},
	}
	for _, c := range refused {
		wantErr(t, c.name, resolve(c.top, c.inc), c.want...)
	}

	// A gate with no reruns re-runs the nearest agent of its own part, even when an include's node comes between.
	gated := docNodes + "  - graph: voluspa/ui-design\n  - { id: spec-gate, kind: gate, gate: spec }\n"
	res = mustResolve(t, request("voluspa/product", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(graphOf("product", "", gated), uiDesign)}))
	if n := byID(t, res.Flat, "spec-gate"); n.Reruns != "spec" {
		t.Errorf("spec-gate reruns %q, want spec, its own part's", n.Reruns)
	}
	if n := byID(t, res.Flat, "design-gate"); n.Reruns != "design" || strings.Contains(string(res.FlatYAML), "reruns: design\n") {
		t.Errorf("design-gate: reruns %q; with no include between, it is left to ParseGraph:\n%s", n.Reruns, res.FlatYAML)
	}
}

func TestAnIncludeCycleIsRefused(t *testing.T) {
	part := func(name, nodes string) tree { return graphOf(name, "", nodes) }
	cycle := voluspaOf(part("a", docNodes+"  - id: b\n    graph: voluspa/b\n"), part("b", "  - id: a\n    graph: voluspa/a\n"))
	_, err := Resolve(request("voluspa/a", map[string]tree{"voluspa": cycle}))
	wantErr(t, "a cycle of two", err, "graph voluspa/b", "voluspa/a", "an include cycle: voluspa/a -> voluspa/b -> voluspa/a")

	self := voluspaOf(part("a", docNodes+"  - id: again\n    graph: voluspa/a\n"))
	_, err = Resolve(request("voluspa/a", map[string]tree{"voluspa": self}))
	wantErr(t, "a graph that includes itself", err, "graph voluspa/a", "an include cycle: voluspa/a -> voluspa/a")

	deep := voluspaOf(part("a", docNodes+"  - graph: voluspa/b\n"), part("b", "  - graph: voluspa/c\n"), part("c", "  - graph: voluspa/b\n"))
	_, err = Resolve(request("voluspa/a", map[string]tree{"voluspa": deep}))
	wantErr(t, "a cycle below the top", err, "graph voluspa/c", "an include cycle: voluspa/a -> voluspa/b -> voluspa/c -> voluspa/b")

	// One part included twice, side by side, is no cycle.
	both := voluspaOf(part("a", docNodes+"  - id: one\n    graph: voluspa/b\n  - id: two\n    graph: voluspa/b\n"), graphOf("b", "", docNodes))
	mustResolve(t, request("voluspa/a", map[string]tree{"voluspa": both}))

	// The graph ygg run runs has no inputs and no outputs.
	for _, head := range []string{"inputs: [spec]\n", "outputs: [spec]\n"} {
		top := voluspaOf(graphOf("product", head, docNodes))
		_, err := Resolve(request("voluspa/product", map[string]tree{"voluspa": top}))
		key, _, _ := strings.Cut(head, ":")
		wantErr(t, "a top graph with "+key, err, "graph voluspa/product", key, "a graph that ygg run runs has none")
	}
}

func TestEveryNodeNamesItsSource(t *testing.T) {
	// outer includes inner with the id x; inner holds an inline node, a step use and a loop use with its reviewers,
	// and includes ui-design with no id.
	inner := graphOf("inner", "inputs: [spec]\noutputs: [plan]\n", `  - { id: draft, kind: agent, role: planner, prompt: prompts/design.md, scratch: true, input: [brief, rejection], output: ygg.design/v1 }
  - graph: voluspa/ui-design
  - id: plan
    step: jormungandr/plan
    bind: { design: draft }
  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: implement
        loop: jormungandr/implement
`)
	outer := graphOf("outer", "", docNodes+"  - id: x\n    graph: voluspa/inner\n"+
		"  - { id: notes, kind: agent, role: planner, prompt: prompts/plan.md, scratch: true, input: [spec, x--plan], output: ygg.design/v1 }\n")
	trees := map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(outer, inner, uiDesign)}
	res := mustResolve(t, request("voluspa/outer", trees))

	o, i, u := "voluspa/outer", "voluspa/inner", "voluspa/ui-design"
	want := map[string][]string{
		"design": {o}, "design-gate": {o}, "spec": {o}, "notes": {o},
		"x--draft": {o, i}, "x--ready": {o, i}, "x--tasks": {o, i},
		"x--plan":              {o, i, "jormungandr/plan"},
		"x--implement":         {o, i, "jormungandr/implement"},
		"x--implement-spec":    {o, i, "jormungandr/implement", "jormungandr/spec-compliance"},
		"x--implement-quality": {o, i, "jormungandr/implement", "jormungandr/quality"},
		"x--ui-outline":        {o, i, u, "jormungandr/ui-outline"},
		"x--ui-recipes":        {o, i, u},
		"x--ui-design":         {o, i, u},
		"x--ui-screen":         {o, i, u, "jormungandr/ui-screen"},
		"x--ui-gate":           {o, i, u},
		"x--ui-docs":           {o, i, u},
	}
	if !equal(res.Record.Sources, want) {
		t.Errorf("Record.Sources =\n %v\nwant\n %v", res.Record.Sources, want)
	}
	for _, n := range res.Flat.All() {
		if _, ok := res.Record.Sources[n.ID]; !ok {
			t.Errorf("node %s has no source", n.ID)
		}
		for _, r := range n.Reviewers {
			if _, ok := res.Record.Sources[n.SessionKey(r)]; !ok {
				t.Errorf("session %s has no source", n.SessionKey(r))
			}
		}
	}
	// The sources are written with their keys sorted, the same bytes each time.
	first, _ := json.Marshal(res.Record.Sources)
	again, _ := json.Marshal(mustResolve(t, request("voluspa/outer", trees)).Record.Sources)
	if string(first) != string(again) {
		t.Errorf("Sources differ between two resolutions:\n%s\n%s", first, again)
	}

	// A refusal of the flat graph names the include chain of each node it names: a gate's target that declares no
	// rejection (named bare, after a colon), and a gate named as gate <id>.
	noRejection := uiSteps.with(tree{"steps/ui-outline/step.yaml": strings.Replace(uiSteps["steps/ui-outline/step.yaml"], "rejection, ", "", 1)})
	_, err := Resolve(request("voluspa/outer", map[string]tree{"jormungandr": noRejection, "voluspa": voluspaOf(outer, inner, uiDesign)}))
	wantErr(t, "a re-run target with no rejection", err, "graph voluspa/outer, resolved", "declare rejection",
		"node x--ui-outline comes from step jormungandr/ui-outline, used as node ui-outline of graph voluspa/ui-design, included by graph voluspa/inner, included as x by graph voluspa/outer",
		"node x--ui-gate comes from graph voluspa/ui-design, included by graph voluspa/inner, included as x by graph voluspa/outer")
	later := uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "reruns: ui-outline", "reruns: ui-docs", 1)})
	_, err = Resolve(request("voluspa/outer", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(outer, inner, later)}))
	wantErr(t, "a gate re-running a later node", err, "graph voluspa/outer, resolved", "gate x--ui-gate re-runs",
		"node x--ui-gate comes from graph voluspa/ui-design, included by graph voluspa/inner, included as x by graph voluspa/outer",
		"node x--ui-docs comes from graph voluspa/ui-design, included by graph voluspa/inner, included as x by graph voluspa/outer")
	// A refusal that names a reviewer's session key in quotes names the session's source: loop a's reviewer x-spec
	// and loop a-x's reviewer spec share the key a-x-spec.
	twin := uiSteps.with(tree{"loops/twin/loop.yaml": "name: twin\nversion: 1.0.0\nimplementer: leaf\nrole: implementer\n" +
		"input: [task]\noutput: ygg.implement/v1\nreviewers:\n  - { id: x-spec, step: jormungandr/spec-compliance }\n"})
	shared := graphOf("shared", "", docNodes+"  - id: plan\n    step: jormungandr/plan\n  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }\n"+
		"  - id: tasks\n    kind: foreach\n    over: tasks\n    nodes:\n      - id: a-x\n        loop: jormungandr/implement\n      - id: a\n        loop: jormungandr/twin\n")
	_, err = Resolve(request("voluspa/shared", map[string]tree{"jormungandr": twin, "voluspa": voluspaOf(shared)}))
	wantErr(t, "two reviewers of one session key", err, "graph voluspa/shared, resolved", "session key \"a-x-spec\"",
		"session a-x-spec comes from loop jormungandr/twin, used as node a of graph voluspa/shared")
	// A refusal that names a node bare, after "and", names its source too.
	recipes := uiDesign.with(tree{"graphs/ui-design/graph.yaml": strings.Replace(uiDesign["graphs/ui-design/graph.yaml"], "reruns: ui-outline", "reruns: ui-recipes", 1)})
	_, err = Resolve(request("voluspa/outer", map[string]tree{"jormungandr": uiSteps, "voluspa": voluspaOf(outer, inner, recipes)}))
	wantErr(t, "a UI gate re-running a node that is not the design's", err, "graph voluspa/outer, resolved", "gate ui",
		"node x--ui-recipes comes from graph voluspa/ui-design, included by graph voluspa/inner, included as x by graph voluspa/outer")
}
