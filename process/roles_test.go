package process

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

// The graph of testdata/roles has every way that a session comes into a flat graph: inline nodes, a step, a loop and
// its reviewers, a foreach, a fanout, included graphs with and without an id and two deep, and a role that a parameter
// gives. No graph there says which agent or model a role has. The flat graph and its hash were made before a graph could
// say so, and they never change, since a run compares the hash with the one that it kept.
func TestAGraphWithoutRolesIsUnchanged(t *testing.T) {
	const hash = "7dd47c7fb6c2da0469bcec264e4071f9dbf6d58c3d9ace42392fc03d89bc6693"
	dir := filepath.Join("testdata", "roles")
	libs := map[string]Library{}
	for _, name := range []string{"jormungandr", "voluspa"} {
		libs[name] = Library{Name: name, FS: os.DirFS(filepath.Join(dir, name)), Commit: commitOf(name)}
	}
	res := mustResolve(t, Request{Graph: "voluspa/product", Libraries: libs})
	want, err := os.ReadFile(filepath.Join(dir, "product.flat.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(res.FlatYAML) != string(want) {
		t.Errorf("the flat graph changed:\n%s\nwant:\n%s", res.FlatYAML, want)
	}
	if res.Record.FlatSHA256 != hash {
		t.Errorf("the hash of the flat graph is %s, want %s", res.Record.FlatSHA256, hash)
	}
}

// lookSteps is uiSteps with a step whose role is a parameter, reviewer when nobody says another.
var lookSteps = uiSteps.with(tree{
	"steps/look/step.yaml": "name: look\nversion: 1.0.0\nprompt: prompt.md\nscratch: true\ninput: [brief, rejection]\noutput: ygg.reuse-review/v1\nparams:\n  who: { kind: role, default: reviewer, sets: role }\n",
	"steps/look/prompt.md": "Look at the `brief`.\n",
})

// look is the one node of a graph that holds a use of that step.
const look = "  - { id: look, step: jormungandr/look }\n"

// roles writes the roles of a graph, each "<role> <model>" on the agent pi.
func roles(list ...string) string {
	out := "roles:\n"
	for _, r := range list {
		role, model, _ := strings.Cut(r, " ")
		out += "  " + role + ": { agent: pi, model: " + model + " }\n"
	}
	return out
}

// chosen resolves the graph voluspa/<name> of the graphs, and gives the choice of each step as "<model> <graph>", "" for
// none, by its name.
func chosen(t *testing.T, name string, set map[string]string, graphs ...tree) (map[string]string, *Resolved) {
	t.Helper()
	req := request("voluspa/"+name, map[string]tree{"jormungandr": lookSteps, "voluspa": voluspaOf(graphs...)})
	req.Run = set
	res := mustResolve(t, req)
	out := map[string]string{}
	add := func(step string, c *schema.Chosen) {
		out[step] = ""
		if c != nil {
			out[step] = c.Model + " " + c.Graph
		}
	}
	for _, n := range res.Flat.All() {
		if agentOrLoop(n) {
			add(n.ID, n.Choice)
		}
		for _, r := range n.Reviewers {
			add(n.SessionKey(r), r.Choice)
		}
	}
	return out, res
}

func wantChoices(t *testing.T, got, want map[string]string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("the choices are %v, want %v", got, want)
	}
}

func TestEachGraphsChoiceHoldsForItsOwnSteps(t *testing.T) {
	strict := graphOf("strict", roles("reviewer strict-model"), look)
	kind := graphOf("kind", roles("reviewer kind-model"), look)
	silent := graphOf("silent", "", look)
	top := graphOf("top", roles("reviewer top-model", "planner plan-model", "designer draw-model", "implementer build-model"), docNodes+
		"  - { id: one, graph: voluspa/strict }\n  - { id: two, graph: voluspa/kind }\n  - { id: three, graph: voluspa/silent }\n  - { id: again, graph: voluspa/strict }\n"+
		"  - graph: voluspa/ui-design\n"+
		`  - { id: plan, step: jormungandr/plan }
  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - { id: implement, loop: jormungandr/implement }
      - id: polish
        kind: loop
        realm: leaf
        role: implementer
        input: [task, open_findings, check_results, rejection, refusal]
        output: ygg.implement/v1
        reviewers:
          - { id: taste, role: reviewer, prompt: prompts/taste.md, input: [task, change], output: ygg.review/v1 }
          - { id: law, role: lawyer, prompt: prompts/taste.md, input: [task, change], output: ygg.review/v1 }
`).with(tree{"graphs/top/prompts/taste.md": "Judge the `change`.\n"})
	got, res := chosen(t, "top", nil, top, strict, kind, silent, uiDesign)
	const planner, reviewer, designer = "plan-model voluspa/top", "top-model voluspa/top", "draw-model voluspa/top"
	const implementer = "build-model voluspa/top" // of a loop part and of a loop that the graph writes
	wantChoices(t, got, map[string]string{
		"design": planner, "spec": planner, "plan": planner,
		"one--look": "strict-model voluspa/strict", "two--look": "kind-model voluspa/kind", "again--look": "strict-model voluspa/strict",
		"three--look": reviewer,
		"ui-outline":  planner, "ui-recipes": planner, "ui-screen": designer,
		"implement": implementer, "implement-spec": reviewer, "implement-quality": reviewer,
		"polish": implementer, "polish-taste": reviewer, "polish-law": "",
	})
	if strings.Contains(string(res.FlatYAML), "roles:") || res.Flat.Roles != nil {
		t.Errorf("the flat graph has roles, which cannot say whose they are:\n%s", res.FlatYAML)
	}
	if n := strings.Count(string(res.FlatYAML), "choice:"); n != 15 {
		t.Errorf("the flat graph writes %d choices, want 15", n)
	}
	if _, err := schema.ParseGraph("graph.yaml", res.FlatYAML); err == nil {
		t.Error("ParseGraph() takes the choices of a resolved graph, as if a person might write them")
	}

	// All that a graph chooses comes through, and what it leaves out is left out.
	whole := graphOf("whole", "roles:\n  reviewer: { agent: opencode, model: glm-5, reasoning: \"off\" }\n", look)
	_, res = chosen(t, "whole", nil, whole)
	want := schema.Chosen{Choice: schema.Choice{Agent: "opencode", Model: "glm-5", Reasoning: "off"}, Graph: "voluspa/whole"}
	if c := byID(t, res.Flat, "look").Choice; c == nil || *c != want {
		t.Errorf("Choice = %+v, want %+v", c, want)
	}

	// Run on its own, a graph has the same choice as where it is included, and a silent one has none.
	got, _ = chosen(t, "strict", nil, strict)
	wantChoices(t, got, map[string]string{"look": "strict-model voluspa/strict"})
	got, _ = chosen(t, "silent", nil, silent)
	wantChoices(t, got, map[string]string{"look": ""})
}

func TestASilentGraphIsAnsweredByTheOneAroundIt(t *testing.T) {
	inner := graphOf("inner", "", look+"  - { id: note, kind: agent, role: writer, prompt: prompts/design.md, scratch: true, input: [brief, rejection], output: ygg.design/v1 }\n")
	through := "  - { id: in, graph: voluspa/inner }\n"
	quiet := graphOf("quiet", "", through)
	left := graphOf("left", roles("reviewer left-model"), through)
	right := graphOf("right", roles("reviewer right-model", "writer right-writer"), through)
	graphs := []tree{inner, quiet, left, right}
	uses := "  - { id: q, graph: voluspa/quiet }\n  - { id: l, graph: voluspa/left }\n  - { id: r, graph: voluspa/right }\n  - { graph: voluspa/inner }\n"

	got, _ := chosen(t, "top", nil, append(graphs, graphOf("top", roles("reviewer top-model", "writer top-writer"), uses))...)
	wantChoices(t, got, map[string]string{
		"look": "top-model voluspa/top", "note": "top-writer voluspa/top",
		"q--in--look": "top-model voluspa/top", "q--in--note": "top-writer voluspa/top", // through two that are silent
		"l--in--look": "left-model voluspa/left", "l--in--note": "top-writer voluspa/top", // left says nothing of the writer
		"r--in--look": "right-model voluspa/right", "r--in--note": "right-writer voluspa/right",
	})
	// Where no graph answers, nothing is written: factory.yaml says.
	got, _ = chosen(t, "top", nil, append(graphs, graphOf("top", "", uses))...)
	wantChoices(t, got, map[string]string{
		"look": "", "note": "", "q--in--look": "", "q--in--note": "", "l--in--look": "left-model voluspa/left", "l--in--note": "",
		"r--in--look": "right-model voluspa/right", "r--in--note": "right-writer voluspa/right",
	})
}

// The role that a step has in this run decides, whoever gave it that role.
func TestARoleFromAParameterHasItsChoice(t *testing.T) {
	part := graphOf("part", "params:\n  who: { kind: role, default: reviewer, sets: look.who }\n"+roles("reviewer part-model"), look)
	top := graphOf("top", "params:\n  second: { kind: role, default: second-reviewer, sets: b.who }\n  own: { kind: role, default: reviewer, sets: look.who }\n"+
		roles("reviewer top-model", "second-reviewer second-model"),
		look+"  - { id: a, graph: voluspa/part }\n  - { id: b, graph: voluspa/part }\n")
	got, _ := chosen(t, "top", nil, top, part)
	wantChoices(t, got, map[string]string{"look": "top-model voluspa/top", "a--look": "part-model voluspa/part", "b--look": "second-model voluspa/top"})

	got, _ = chosen(t, "top", map[string]string{"second": "reviewer", "own": "second-reviewer"}, top, part)
	wantChoices(t, got, map[string]string{"look": "second-model voluspa/top", "a--look": "part-model voluspa/part", "b--look": "part-model voluspa/part"})

	// A role that no graph knows is factory.yaml's. The choices that no step takes in this run are no fault: with the
	// graph's own parameters each has a step.
	got, _ = chosen(t, "top", map[string]string{"second": "other", "own": "other"}, top, part)
	wantChoices(t, got, map[string]string{"look": "", "a--look": "part-model voluspa/part", "b--look": ""})
}

func TestARoleThatNoStepHasIsRefused(t *testing.T) {
	speaks := graphOf("speaks", roles("reviewer own-model"), look)
	silent := graphOf("silent", "params:\n  who: { kind: role, default: reviewer, sets: look.who }\n", look)
	typo := graphOf("typo", "params:\n  who: { kind: role, default: reviewer, sets: look.who }\n"+roles("reviewer own-model", "reviwer other-model"), look)
	for name, c := range map[string]struct {
		roles, nodes string
		set          map[string]string
		want         []string // none: it resolves
	}{
		"a step of its own":                 {roles("reviewer m"), look, nil, nil},
		"a step of a silent graph":          {roles("reviewer m"), "  - graph: voluspa/silent\n", nil, nil},
		"no step":                           {roles("reviewer m", "planner m"), look, nil, []string{"graph voluspa/top", "roles.planner", "no step", "with the graph's own parameters"}},
		"a step of a graph that speaks":     {roles("reviewer m"), "  - graph: voluspa/speaks\n", nil, []string{"graph voluspa/top", "roles.reviewer", "no step", "with the graph's own parameters"}},
		"a slip in an included graph":       {"", "  - { id: x, graph: voluspa/typo }\n", nil, []string{"graph voluspa/typo", "roles.reviwer", "no step", "with the graph's own parameters"}},
		"a slip where the use gives a role": {"", "  - { id: x, graph: voluspa/typo, with: { who: other } }\n", nil, []string{"graph voluspa/typo", "roles.reviwer", "no step", "with the graph's own parameters"}},
		"a slip where the operator gives a role": {"params:\n  who: { kind: role, default: reviewer, sets: look.who }\n" + roles("reviewer m", "reviwer m"), look,
			map[string]string{"who": "other"}, []string{"graph voluspa/top", "roles.reviwer", "no step", "with the graph's own parameters"}},
	} {
		trees := map[string]tree{"jormungandr": lookSteps, "voluspa": voluspaOf(graphOf("top", c.roles, c.nodes), speaks, silent, typo)}
		req := request("voluspa/top", trees)
		req.Run = c.set
		_, err := Resolve(req)
		if c.want != nil {
			wantErr(t, name, err, c.want...)
		} else if err != nil {
			t.Errorf("%s: Resolve() = %v", name, err)
		}
	}
}
