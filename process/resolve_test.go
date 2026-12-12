package process

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// kinds holds inline nodes of the kinds and places Voluspa's software graph lacks: an exec, a reviewed fanout that
// writes reviews: 0, a top-level loop with its prompt, checks and a reviewer, input_names a part writes, and a merge.
const kinds = `  - { id: setup, kind: exec, run: [make, setup], repo: api, timeout: 1500ms }
  - { id: outline, kind: agent, role: planner, prompt: prompts/outline.md, scratch: true, input: [brief, rejection], output: ygg.ui-outline/v1 }
  - id: designs
    kind: fanout
    over: outline
    assemble: ygg.ui/v1
    render: skip
    reviews: 0
    parallel: 2
    nodes:
      - { id: screen, kind: agent, role: designer, prompt: prompts/screen.md, scratch: true, input: [outline, rejection], output: ygg.ui-screen/v1 }
      - { id: review, kind: agent, scratch: true, role: design-reviewer, prompt: prompts/review.md, input: [outline, screen], output: ygg.ui-review/v1 }
  - id: build
    kind: loop
    repo: api
    role: implementer
    prompt: prompts/build.md
    max_turns: 5
    max_tokens: 100
    timeout: 1h
    attempts: 2
    input: [brief, outline, refusal]
    input_names: {outline: plan}
    output: ygg.implement/v1
    checks: [test]
    reviewers:
      - { id: style, role: reviewer, prompt: prompts/style.md, skills: [ponytail-review], max_turns: 3, timeout: 90s, input: [brief, change], input_names: {change: diff}, output: ygg.review/v1 }
  - { id: land, kind: merge, repo: api, checks: [test], timeout: 5m, back_to: build, returns: 3 }
`

var servesLine = regexp.MustCompile(`(?m)^serves: \[[^\]]*\]\n`)

// prompts lists every prompt path of the nodes, bodies and reviewers included.
func prompts(nodes []schema.Node) []string {
	var out []string
	for _, n := range nodes {
		if n.Prompt != "" {
			out = append(out, n.Prompt)
		}
		for _, r := range n.Reviewers {
			out = append(out, r.Prompt)
		}
		out = append(out, prompts(n.Body)...)
	}
	return out
}

// underPart rewrites the prompt paths of the nodes as the resolver names them: under the part's folder.
func underPart(nodes []schema.Node, prefix string) {
	for i := range nodes {
		if nodes[i].Prompt != "" {
			nodes[i].Prompt = prefix + nodes[i].Prompt
		}
		for j := range nodes[i].Reviewers {
			nodes[i].Reviewers[j].Prompt = prefix + nodes[i].Reviewers[j].Prompt
		}
		underPart(nodes[i].Body, prefix)
	}
}

func hashOf(t *testing.T, tr tree, dir string) string {
	t.Helper()
	h, err := schema.HashTree(tr.fs(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestAGraphOfInlineNodesResolvesToItself(t *testing.T) {
	voluspaCopy, err := os.ReadFile("../schema/testdata/parts/graph.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, part  string
		designInput bool
		serves      []string
	}{
		{"software", string(voluspaCopy), false, []string{"midgard-react", "helheim-go"}},
		{"kinds", "name: kinds\ndesign_input: true\n" + graphHead + "nodes:\n" + kinds, true, []string{"midgard-react"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			legacy := servesLine.ReplaceAllString(strings.Replace(c.part, "schema: 3\n", "schema: 2\n", 1), "")
			legacy = strings.Replace(legacy, "design_input: true\n", "", 1)
			want, err := schema.ParseGraph("graph.yaml", []byte(legacy))
			if err != nil {
				t.Fatalf("the part as schema 2: %v", err)
			}
			dir := "graphs/" + c.name
			lib := tree{
				"library.yaml":         "name: voluspa\nlevels: [graphs]\n",
				dir + "/graph.yaml":    c.part,
				dir + "/README.md":     "Not a prompt: the flat graph names no such file.\n",
				dir + "/notes/plan.md": "Nor this.\n",
			}
			for _, p := range prompts(want.Nodes) {
				lib[dir+"/"+p] = "The prompt " + p + ", which names no input.\n"
			}
			res := mustResolve(t, request("voluspa/"+c.name, map[string]tree{"voluspa": lib}))

			prefix := "parts/voluspa/graphs/" + c.name + "/"
			wantFiles := map[string][]byte{}
			for _, p := range prompts(want.Nodes) {
				wantFiles[prefix+p] = []byte(lib[dir+"/"+p])
			}
			underPart(want.Nodes, prefix)
			if !sameGraph(res.Flat, want) {
				t.Errorf("the flat graph is not the part's own:\n got %+v\nwant %+v\n%s", res.Flat.Nodes, want.Nodes, res.FlatYAML)
			}
			if !equal(res.Files, wantFiles) {
				t.Errorf("Files = %v\nwant %v", keys(res.Files), keys(wantFiles))
			}
			if res.Name != c.name || res.Version != want.Version || res.DesignInput != c.designInput || !equal(res.Serves, c.serves) {
				t.Errorf("Name %q Version %q DesignInput %v Serves %v", res.Name, res.Version, res.DesignInput, res.Serves)
			}
			wantParts := []schema.ProcessPart{{Ref: "voluspa/" + c.name, Level: schema.LevelGraph, Version: want.Version,
				Commit: commitOf("voluspa"), SHA256: hashOf(t, lib, dir)}}
			if !equal(res.Record.Parts, wantParts) {
				t.Errorf("Record.Parts = %+v\nwant %+v", res.Record.Parts, wantParts)
			}
		})
	}
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func minutes(n int) schema.Duration { return schema.Duration(time.Duration(n) * time.Minute) }

const uses = docNodes + `  - id: plan
    step: jormungandr/plan
  - id: reuse
    step: jormungandr/reuse-review
    reviews: plan
  - id: notes
    step: jormungandr/notes
    repo: docs-site
  - { id: plan-gate, kind: gate, gate: plan, reruns: plan }
`

func TestAStepUseBecomesAnAgentNode(t *testing.T) {
	trees := map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("uses", uses)}
	res := mustResolve(t, request("voluspa/uses", trees))
	want := []schema.Node{
		{ID: "plan", Kind: schema.KindAgent, Role: "planner", Prompt: "parts/jormungandr/steps/plan/prompt.md", Scratch: true,
			MaxTurns: 25, Skills: []string{"ponytail-review"}, Input: []string{"spec", "design", "decisions", "rejection", "date"},
			Output: "ygg.plan/v1", Timeout: minutes(30)},
		{ID: "reuse", Kind: schema.KindAgent, Role: "reviewer", Prompt: "parts/jormungandr/steps/reuse-review/prompts/review.md",
			Scratch: true, MaxTurns: 15, Input: []string{"plan", "spec", "rejection"}, Output: "ygg.reuse-review/v1",
			Timeout: minutes(10), Reviews: "plan"},
		{ID: "notes", Kind: schema.KindAgent, Role: "writer", Prompt: "parts/jormungandr/steps/notes/prompt.md", MaxTurns: 5,
			MaxTokens: 9000, Input: []string{"plan"}, Output: "ygg.design/v1", Repo: "docs-site"},
	}
	if len(res.Flat.Nodes) != 7 {
		t.Fatalf("the flat graph holds %d nodes, want 7:\n%s", len(res.Flat.Nodes), res.FlatYAML)
	}
	if got := res.Flat.Nodes[3:6]; !equal(got, want) {
		t.Errorf("the step uses resolve to\n %+v\nwant\n %+v", got, want)
	}
	wantFiles := map[string]string{
		"parts/voluspa/graphs/uses/prompts/design.md":            trees["voluspa"]["graphs/uses/prompts/design.md"],
		"parts/voluspa/graphs/uses/prompts/spec.md":              trees["voluspa"]["graphs/uses/prompts/spec.md"],
		"parts/jormungandr/steps/plan/prompt.md":                 jormungandr["steps/plan/prompt.md"],
		"parts/jormungandr/steps/reuse-review/prompts/review.md": jormungandr["steps/reuse-review/prompts/review.md"],
		"parts/jormungandr/steps/notes/prompt.md":                jormungandr["steps/notes/prompt.md"],
	}
	if len(res.Files) != len(wantFiles) {
		t.Errorf("Files = %v, want %d files", keys(res.Files), len(wantFiles))
	}
	for p, s := range wantFiles {
		if string(res.Files[p]) != s {
			t.Errorf("Files[%s] = %q, want %q", p, res.Files[p], s)
		}
	}
	part := func(ref string, lv schema.Level, version, dir string) schema.ProcessPart {
		lib, _, _ := strings.Cut(ref, "/")
		return schema.ProcessPart{Ref: ref, Level: lv, Version: version, Commit: commitOf(lib), SHA256: hashOf(t, trees[lib], dir)}
	}
	wantParts := []schema.ProcessPart{
		part("jormungandr/notes", schema.LevelStep, "2.0.0", "steps/notes"),
		part("jormungandr/plan", schema.LevelStep, "1.4.0", "steps/plan"),
		part("jormungandr/reuse-review", schema.LevelStep, "1.0.0", "steps/reuse-review"),
		part("voluspa/uses", schema.LevelGraph, "1.2.0", "graphs/uses"),
	}
	if !equal(res.Record.Parts, wantParts) {
		t.Errorf("Record.Parts = %+v\nwant %+v", res.Record.Parts, wantParts)
	}

	// A local library records no commit.
	req := request("voluspa/uses", trees)
	j := req.Libraries["jormungandr"]
	j.Local, j.Commit = true, ""
	req.Libraries["jormungandr"] = j
	if res := mustResolve(t, req); res.Record.Parts[0].Commit != "" || res.Record.Parts[3].Commit != commitOf("voluspa") {
		t.Errorf("a local library: Record.Parts = %+v", res.Record.Parts)
	}

	// The use's with takes the value of the step's parameter, within its bounds; the default otherwise.
	withTurns := func(v string) string {
		return strings.Replace(uses, "    step: jormungandr/plan\n", "    step: jormungandr/plan\n    with: { "+v+" }\n", 1)
	}
	res = mustResolve(t, request("voluspa/uses", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("uses", withTurns("turns: 30"))}))
	if res.Flat.Nodes[3].MaxTurns != 30 {
		t.Errorf("with turns 30: max_turns = %d", res.Flat.Nodes[3].MaxTurns)
	}
	_, err := Resolve(request("voluspa/uses", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("uses", withTurns("turns: 99"))}))
	wantErr(t, "with turns 99", err, "voluspa/uses", "node plan", "parameter turns", "jormungandr/plan", "99 is outside 1 to 50")
	_, err = Resolve(request("voluspa/uses", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("uses", withTurns("rounds: 3"))}))
	wantErr(t, "with an unknown parameter", err, "voluspa/uses", "node plan", "rounds", "not a parameter of step jormungandr/plan")

	// A refusal of the flat graph names the part its node comes from.
	gated := voluspa("uses", uses+"  - { id: notes-gate, kind: gate, gate: plan, reruns: notes }\n")
	_, err = Resolve(request("voluspa/uses", map[string]tree{"jormungandr": jormungandr, "voluspa": gated}))
	wantErr(t, "a gate re-running a step that declares no rejection", err, "voluspa/uses", "declare rejection", "node notes", "step jormungandr/notes")

	// A source only a loop reads is refused on the agent node a step becomes.
	changed := jormungandr.with(tree{"steps/notes/step.yaml": strings.Replace(jormungandr["steps/notes/step.yaml"], "input: [plan]", "input: [plan, change]", 1)})
	_, err = Resolve(request("voluspa/uses", map[string]tree{"jormungandr": changed, "voluspa": voluspa("uses", uses)}))
	wantErr(t, "a loop's source on an agent", err, "voluspa/uses, resolved", "node notes: input change is a source only for a loop", "step jormungandr/notes")

	// A use's reviews names an earlier scratch agent.
	bad := voluspa("uses", strings.Replace(uses, "    reviews: plan\n", "    reviews: notes-x\n", 1))
	_, err = Resolve(request("voluspa/uses", map[string]tree{"jormungandr": jormungandr, "voluspa": bad}))
	wantErr(t, "reviews naming no node", err, "voluspa/uses", "node reuse", "step jormungandr/reuse-review")
}

func TestALoopUseBecomesALoopWithItsReviewers(t *testing.T) {
	trees := map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("software", software)}
	res := mustResolve(t, request("voluspa/software", trees))
	foreach := res.Flat.Nodes[len(res.Flat.Nodes)-1]
	if foreach.ID != "tasks" || len(foreach.Body) != 2 {
		t.Fatalf("the last node = %+v", foreach)
	}
	want := schema.Node{ID: "implement", Kind: schema.KindLoop, RealmFrom: schema.RealmLeaf, Role: "implementer",
		Input: []string{"task", "open_findings", "check_results", "rejection", "refusal"}, Output: "ygg.implement/v1",
		Attempts: 4, MaxTurns: 60, Timeout: minutes(30),
		Reviewers: []schema.Reviewer{
			{ID: "spec", Role: "reviewer", Prompt: "parts/jormungandr/steps/spec-compliance/prompt.md", MaxTurns: 20,
				Timeout: minutes(10), Input: []string{"task", "change", "open_findings"}, Output: "ygg.review/v1"},
			{ID: "quality", Role: "reviewer", Prompt: "parts/jormungandr/steps/quality/prompt.md", Skills: []string{"ponytail-review"},
				MaxTurns: 12, Timeout: minutes(10), Input: []string{"task", "change"}, Output: "ygg.review/v1"},
		}}
	if !equal(foreach.Body[0], want) {
		t.Errorf("the loop use resolves to\n %+v\nwant\n %+v", foreach.Body[0], want)
	}
	for _, p := range []string{"parts/jormungandr/steps/spec-compliance/prompt.md", "parts/jormungandr/steps/quality/prompt.md"} {
		if _, ok := res.Files[p]; !ok {
			t.Errorf("Files lacks %s: %v", p, keys(res.Files))
		}
	}
	var refs []string
	for _, p := range res.Record.Parts {
		refs = append(refs, p.Ref+" "+string(p.Level)+" "+p.Version)
	}
	wantRefs := []string{"jormungandr/implement loops 1.0.0", "jormungandr/plan steps 1.4.0", "jormungandr/quality steps 1.1.0",
		"jormungandr/spec-compliance steps 1.0.0", "voluspa/software graphs 1.2.0"}
	if !equal(refs, wantRefs) {
		t.Errorf("Record.Parts = %v, want %v", refs, wantRefs)
	}

	// Reviewers set by a parameter of kind steps take their step's part name as id, in the order given.
	lean := jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"],
		"reviewers:\n  - { id: spec, step: jormungandr/spec-compliance }\n  - { id: quality, step: jormungandr/quality }\n",
		"", 1) + "  reviewers: { kind: steps, default: [jormungandr/quality, jormungandr/spec-compliance], sets: reviewers }\n"})
	res = mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": lean, "voluspa": voluspa("software", software)}))
	loop := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0]
	if len(loop.Reviewers) != 2 || loop.Reviewers[0].ID != "quality" || loop.Reviewers[1].ID != "spec-compliance" {
		t.Errorf("reviewers by a parameter: %+v", loop.Reviewers)
	}

	// A reviewer's step returns the review, and runs neither in a scratch workspace, read-only nor on a condition.
	refused := []struct{ name, step, want string }{
		{"scratch", strings.Replace(jormungandr["steps/quality/step.yaml"], "role: reviewer\n", "role: reviewer\nscratch: true\n", 1), "scratch"},
		{"read_only", strings.Replace(jormungandr["steps/quality/step.yaml"], "role: reviewer\n", "role: reviewer\nread_only: true\n", 1), "read_only"},
		{"when", strings.Replace(jormungandr["steps/quality/step.yaml"], "role: reviewer\n", "role: reviewer\nwhen: ui-realm\n", 1), "when"},
		{"output", strings.Replace(jormungandr["steps/quality/step.yaml"], "output: ygg.review/v1", "output: ygg.design/v1", 1), "ygg.review/v1"},
	}
	for _, c := range refused {
		lib := jormungandr.with(tree{"steps/quality/step.yaml": c.step})
		_, err := Resolve(request("voluspa/software", map[string]tree{"jormungandr": lib, "voluspa": voluspa("software", software)}))
		wantErr(t, "a reviewer's step with "+c.name, err, "jormungandr/implement", "reviewer quality", "jormungandr/quality", c.want)
	}

	// A loop names only the switches the engine offers.
	switched := jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"],
		"timeout: 30m\n", "timeout: 30m\nswitches: { strict-scope: true }\n", 1)})
	req := request("voluspa/software", map[string]tree{"jormungandr": switched, "voluspa": voluspa("software", software)})
	_, err := Resolve(req)
	wantErr(t, "a switch the engine does not offer", err, "jormungandr/implement", "strict-scope", "switch")
	req.Switches = []string{"strict-scope"}
	mustResolve(t, req)

	// The flat graph is checked as schema 2, and a refusal names the part its node comes from: the node a back_to names
	// declares refusal, and a reviewer's session key is no node's id.
	noRefusal := jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"], ", rejection, refusal]", ", rejection]", 1)})
	_, err = Resolve(request("voluspa/software", map[string]tree{"jormungandr": noRefusal, "voluspa": voluspa("software", software)}))
	wantErr(t, "a back_to whose loop declares no refusal", err, "voluspa/software, resolved", "land goes back to it with a refusal; declare refusal",
		"node implement comes from loop jormungandr/implement, used as node implement of graph voluspa/software")
	keyed := voluspa("software", software+"  - { id: implement-spec, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [brief], output: ygg.spec/v1 }\n")
	_, err = Resolve(request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": keyed}))
	wantErr(t, "a session key that is a node id", err, "voluspa/software, resolved", "session key \"implement-spec\" is also a node id",
		"node implement comes from loop jormungandr/implement", "node implement-spec comes from graph voluspa/software")

	// A loop whose implementer is a step is refused, naming the loop: this resolver gives a loop node only to the
	// task leaf's implementer.
	stepped := jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"],
		"implementer: leaf", "implementer: jormungandr/plan", 1)})
	_, err = Resolve(request("voluspa/software", map[string]tree{"jormungandr": stepped, "voluspa": voluspa("software", software)}))
	wantErr(t, "a step implementer", err, "jormungandr/implement", "implementer jormungandr/plan")
}

// uiChecked is jormungandr with a reviewer step that reads a name, ui, and a loop that uses it.
var uiChecked = jormungandr.with(tree{
	"steps/ui-check/step.yaml": "name: ui-check\nversion: 1.0.0\nrole: reviewer\nprompt: prompt.md\ninput: [task, change, ui]\noutput: ygg.review/v1\n",
	"steps/ui-check/prompt.md": "Check the `change` against the `ui`.\n",
	"loops/implement-ui/loop.yaml": "name: implement-ui\nversion: 1.0.0\nimplementer: leaf\nrole: implementer\ninput: [task, ui]\n" +
		"output: ygg.implement/v1\nreviewers:\n  - { id: ui, step: jormungandr/ui-check }\n",
})

func TestAnInputNameBindsByBindOrByScope(t *testing.T) {
	// requirements writes the spec under another id: the use binds the step's name spec to it.
	const head = `  - { id: design, kind: agent, role: planner, prompt: prompts/design.md, scratch: true, input: [brief, decisions, rejection, date], output: ygg.design/v1 }
  - { id: design-gate, kind: gate, gate: design }
  - { id: requirements, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [design, decisions, brief, rejection, date], output: ygg.spec/v1 }
`
	graph := func(use string) map[string]tree {
		return map[string]tree{"jormungandr": uiChecked, "voluspa": voluspa("bound", head+use)}
	}
	res := mustResolve(t, request("voluspa/bound", graph("  - id: plan\n    step: jormungandr/plan\n    bind: { spec: requirements }\n")))
	plan := res.Flat.Nodes[3]
	if !equal(plan.Input, []string{"requirements", "design", "decisions", "rejection", "date"}) ||
		!equal(plan.InputNames, map[string]string{"requirements": "spec"}) {
		t.Errorf("bound: input %v input_names %v", plan.Input, plan.InputNames)
	}
	if !strings.Contains(string(res.FlatYAML), "input_names:") {
		t.Errorf("FlatYAML writes no input_names:\n%s", res.FlatYAML)
	}
	if plan.InputName("requirements") != "spec" || plan.InputName("design") != "design" {
		t.Errorf("InputName: %q %q", plan.InputName("requirements"), plan.InputName("design"))
	}

	// By scope, a name is the id of an earlier node: no input_names.
	res = mustResolve(t, request("voluspa/bound", map[string]tree{"jormungandr": uiChecked, "voluspa": voluspa("bound", docNodes+"  - id: plan\n    step: jormungandr/plan\n")}))
	if plan := res.Flat.Nodes[3]; plan.InputNames != nil || strings.Contains(string(res.FlatYAML), "input_names") {
		t.Errorf("by scope: input_names %v", plan.InputNames)
	}

	// A loop use's bind reaches its reviewers' names.
	const uiNodes = docNodes + `  - { id: ui-screens, kind: agent, role: designer, prompt: prompts/ui.md, scratch: true, input: [spec], output: ygg.ui/v1 }
  - id: plan
    step: jormungandr/plan
  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: implement
        loop: jormungandr/implement-ui
        bind: { ui: ui-screens }
`
	lib := voluspa("ui", uiNodes).with(tree{"graphs/ui/prompts/ui.md": "Draw the screens of the `spec`.\n"})
	res = mustResolve(t, request("voluspa/ui", map[string]tree{"jormungandr": uiChecked, "voluspa": lib}))
	loop := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0]
	if !equal(loop.Input, []string{"task", "ui-screens"}) || !equal(loop.InputNames, map[string]string{"ui-screens": "ui"}) ||
		!equal(loop.Reviewers[0].Input, []string{"task", "change", "ui-screens"}) ||
		!equal(loop.Reviewers[0].InputNames, map[string]string{"ui-screens": "ui"}) {
		t.Errorf("a loop's bind: %+v", loop)
	}

	refused := []struct {
		name, use string
		want      []string
	}{
		{"a name no node binds", "  - id: plan\n    step: jormungandr/plan\n",
			[]string{"voluspa/bound", "node plan", "jormungandr/plan", "input name spec", "binds to no node"}},
		{"a bind to no node", "  - id: plan\n    step: jormungandr/plan\n    bind: { spec: nowhere }\n",
			[]string{"voluspa/bound", "node plan", "jormungandr/plan", "bind spec", "nowhere"}},
		{"a bind to a later node", "  - id: plan\n    step: jormungandr/plan\n    bind: { spec: later }\n  - { id: later, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [brief], output: ygg.spec/v1 }\n",
			[]string{"voluspa/bound", "node plan", "bind spec", "later"}},
		{"a bind of a name the step does not read", "  - id: plan\n    step: jormungandr/plan\n    bind: { spec: requirements, specs: requirements }\n",
			[]string{"voluspa/bound", "node plan", "specs", "not an input name of step jormungandr/plan"}},
		{"a bind of a built-in source", "  - id: plan\n    step: jormungandr/plan\n    bind: { spec: requirements, date: design }\n",
			[]string{"voluspa/bound", "node plan", "date", "built-in source"}},
		{"two names on one node", "  - id: plan\n    step: jormungandr/plan\n    bind: { spec: design }\n",
			[]string{"voluspa/bound", "node plan", "spec", "design", "both bind to node design"}},
		{"a name that is another input's id", "  - { id: spec, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [design], output: ygg.spec/v1 }\n  - id: plan\n    step: jormungandr/plan\n    bind: { spec: requirements, design: spec }\n",
			[]string{"voluspa/bound", "node plan", "jormungandr/plan"}},
		{"a reviewer's name no node binds", "  - id: plan\n    step: jormungandr/plan\n    bind: { spec: requirements }\n  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }\n  - id: tasks\n    kind: foreach\n    over: tasks\n    nodes:\n      - id: implement\n        loop: jormungandr/implement-ui\n",
			[]string{"voluspa/bound", "node implement", "jormungandr/implement-ui", "input name ui", "binds to no node"}},
	}
	for _, c := range refused {
		_, err := Resolve(request("voluspa/bound", graph(c.use)))
		wantErr(t, c.name, err, c.want...)
	}
}

func TestALoopCannotReferenceAGraph(t *testing.T) {
	both := func(loop string) map[string]tree {
		return map[string]tree{
			"jormungandr": jormungandr.with(tree{"loops/implement/loop.yaml": loop}),
			"voluspa":     voluspa("software", software),
		}
	}
	reviewerIsAGraph := strings.Replace(jormungandr["loops/implement/loop.yaml"], "step: jormungandr/quality", "step: voluspa/software", 1)
	_, err := Resolve(request("voluspa/software", both(reviewerIsAGraph)))
	wantErr(t, "a loop's reviewer that is a graph", err,
		"jormungandr/implement (loops) references voluspa/software, a graph: a loop may reference only steps")

	implementerIsAGraph := strings.Replace(jormungandr["loops/implement/loop.yaml"], "implementer: leaf", "implementer: voluspa/software", 1)
	_, err = Resolve(request("voluspa/software", both(implementerIsAGraph)))
	wantErr(t, "a loop's implementer that is a graph", err,
		"jormungandr/implement (loops) references voluspa/software, a graph: a loop may reference only steps")

	reviewerIsALoop := strings.Replace(jormungandr["loops/implement/loop.yaml"], "step: jormungandr/quality", "step: jormungandr/implement", 1)
	_, err = Resolve(request("voluspa/software", both(reviewerIsALoop)))
	wantErr(t, "a loop's reviewer that is a loop", err,
		"jormungandr/implement (loops) references jormungandr/implement, a loop: a loop may reference only steps")

	// A graph may use a loop, but by the key loop: the key says the level.
	trees := map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("software", strings.Replace(software, "loop: jormungandr/implement", "step: jormungandr/implement", 1))}
	_, err = Resolve(request("voluspa/software", trees))
	wantErr(t, "a loop used as a step", err, "graph voluspa/software", "node implement", "jormungandr/implement", "a loop", "write loop: jormungandr/implement")

	// The request runs a graph.
	_, err = Resolve(request("jormungandr/plan", map[string]tree{"jormungandr": jormungandr}))
	wantErr(t, "a request for a step", err, "jormungandr/plan", "a step", "runs a graph")

	// A library that does not list a level holds no part of it.
	stray := voluspa("software", software).with(tree{"steps/check/step.yaml": jormungandr["steps/quality/step.yaml"], "steps/check/prompt.md": "x\n"})
	reviewerInGraphs := strings.Replace(jormungandr["loops/implement/loop.yaml"], "step: jormungandr/quality", "step: voluspa/check", 1)
	_, err = Resolve(request("voluspa/software", map[string]tree{"jormungandr": jormungandr.with(tree{"loops/implement/loop.yaml": reviewerInGraphs}), "voluspa": stray}))
	wantErr(t, "a level the library does not list", err, "jormungandr/implement", "voluspa/check", "library voluspa lists no steps")

	// A graph use names a graph of the library.
	inc := voluspa("software", software+"  - graph: voluspa/other\n")
	_, err = Resolve(request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": inc}))
	wantErr(t, "a graph use of no graph", err, "graph voluspa/software", "the use of graph voluspa/other", "library voluspa has no graph other")
}

func TestResolveIsDeterministic(t *testing.T) {
	trees := func() map[string]tree {
		return map[string]tree{"jormungandr": uiChecked, "voluspa": voluspa("software", software+`  - id: notes
    step: jormungandr/notes
  - id: reuse
    step: jormungandr/reuse-review
    reviews: plan
`)}
	}
	first := mustResolve(t, request("voluspa/software", trees()))
	for i := 0; i < 5; i++ {
		again := mustResolve(t, request("voluspa/software", trees()))
		if string(again.FlatYAML) != string(first.FlatYAML) {
			t.Fatalf("FlatYAML differs:\n%s\n---\n%s", first.FlatYAML, again.FlatYAML)
		}
		if !equal(again.Files, first.Files) || !equal(again.Record, first.Record) {
			t.Fatalf("Files or Record differ:\n%+v\n%+v", first.Record, again.Record)
		}
	}
}

// designed is jormungandr with an implement loop that reads a ui-design, and so do two of its three reviewers.
var designed = jormungandr.with(tree{
	"loops/implement/loop.yaml": strings.NewReplacer(
		"input: [task, open_findings,", "input: [task, ui-design, open_findings,",
		"  - { id: quality, step: jormungandr/quality }\n", "  - { id: quality, step: jormungandr/quality }\n  - { id: simplicity, step: jormungandr/simplicity }\n",
	).Replace(jormungandr["loops/implement/loop.yaml"]),
	"steps/spec-compliance/step.yaml": strings.Replace(jormungandr["steps/spec-compliance/step.yaml"], "[task, change,", "[task, ui-design, change,", 1),
	"steps/quality/step.yaml":         strings.Replace(jormungandr["steps/quality/step.yaml"], "[task, change]", "[task, change, ui-design]", 1),
	"steps/simplicity/step.yaml":      "name: simplicity\nversion: 1.0.0\nrole: reviewer\nprompt: prompt.md\ninput: [task, change]\noutput: ygg.review/v1\n",
	"steps/simplicity/prompt.md":      "Judge the simplicity of the `change`.\n",
})

func TestAUseMayLeaveAnInputUnbound(t *testing.T) {
	use := func(bind string) map[string]tree {
		g := strings.Replace(software, "        loop: jormungandr/implement\n", "        loop: jormungandr/implement\n"+bind, 1)
		return map[string]tree{"jormungandr": designed, "voluspa": voluspa("unbound", g)}
	}
	res := mustResolve(t, request("voluspa/unbound", use("        bind: { ui-design: null }\n")))
	loop := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0]
	if !equal(loop.Input, []string{"task", "open_findings", "check_results", "rejection", "refusal"}) || !equal(loop.Unbound, []string{"ui-design"}) {
		t.Errorf("the loop: input %v unbound %v", loop.Input, loop.Unbound)
	}
	for _, r := range loop.Reviewers {
		want := []string{"ui-design"}
		if r.ID == "simplicity" {
			want = nil
		}
		if slices.Contains(r.Input, "ui-design") || !equal(r.Unbound, want) {
			t.Errorf("reviewer %s: input %v unbound %v, want unbound %v", r.ID, r.Input, r.Unbound, want)
		}
	}
	if len(loop.Reviewers) != 3 || !strings.Contains(string(res.FlatYAML), "unbound:") {
		t.Errorf("%d reviewers; the flat graph writes no unbound:\n%s", len(loop.Reviewers), res.FlatYAML)
	}
	// Without the bind, the same graph is refused as before, and a graph that leaves nothing unbound writes no key.
	_, err := Resolve(request("voluspa/unbound", use("")))
	wantErr(t, "an unread input", err, "input name ui-design", "binds to no node")
	if plain := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("software", software)})); strings.Contains(string(plain.FlatYAML), "unbound") {
		t.Errorf("a graph that leaves nothing unbound writes unbound:\n%s", plain.FlatYAML)
	}

	for _, c := range []struct {
		name, bind string
		want       []string
	}{
		{"a built-in source", "        bind: { ui-design: null, task: null }\n", []string{"task", "built-in source"}},
		{"a name the part does not read", "        bind: { ui-design: null, nothing: null }\n", []string{"nothing", "not an input name of loop jormungandr/implement"}},
		{"an empty string", "        bind: { ui-design: '' }\n", []string{"bind ui-design", "not a node id"}},
	} {
		_, err := Resolve(request("voluspa/unbound", use(c.bind)))
		wantErr(t, c.name, err, c.want...)
	}
}
