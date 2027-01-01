package schema

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir"
)

const toyGraph = `
name: toy
version: 1.0.0
schema: 2
nodes:
  - { id: design, kind: agent, role: planner, prompt: prompts/design.md, timeout: 10m, input: [rejection], output: ygg.design/v1 }
  - { id: design-gate, kind: gate, gate: design }
  - { id: plan, kind: agent, role: planner, prompt: prompts/plan.md, input: [rejection], output: ygg.plan/v1 }
  - { id: dor, kind: exec, run: [test, -s, plan.md] }
  - { id: plan-gate, kind: gate, gate: plan, reruns: plan }
`

func TestParseGraphResolvesWhatARejectionReruns(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(toyGraph))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if got := g.Nodes[1].Reruns; got != "design" {
		t.Errorf("design-gate reruns %q, want design (the node before it)", got)
	}
	if got := g.Nodes[4].Reruns; got != "plan" {
		t.Errorf("plan-gate reruns %q, want plan (named)", got)
	}
	if got := time.Duration(g.Nodes[0].Timeout); got != 10*time.Minute {
		t.Errorf("design timeout = %v, want 10m", got)
	}
	if g.Index("dor") != 3 || g.Index("nope") != -1 {
		t.Errorf("Index() is wrong")
	}
}

func TestParseGraphRefuses(t *testing.T) {
	head := "name: toy\nversion: 1.0.0\nschema: 2\nnodes:\n"
	agent := "  - { id: a, kind: agent, role: planner, prompt: p.md }\n"
	const bySchema = "jsonschema validation failed"
	cases := map[string]struct{ nodes, want string }{
		"a duplicate id":                   {"  - { id: a, kind: exec, run: [echo] }\n  - { id: a, kind: exec, run: [echo] }\n", "used twice"},
		"a loop with nothing in it":        {"  - { id: a, kind: loop }\n", bySchema},
		"a gate with nothing before it":    {"  - { id: g, kind: gate, gate: design }\n", "no agent or loop node before it"},
		"a gate after only exec nodes":     {"  - { id: a, kind: exec, run: [echo] }\n  - { id: g, kind: gate, gate: plan }\n", "no agent or loop node before it"},
		"a gate that re-runs a later node": {agent + "  - { id: g, kind: gate, gate: plan, reruns: b }\n  - { id: b, kind: agent, role: planner, prompt: p.md }\n", "must be an agent or loop node before it"},
		"a gate that re-runs a gate":       {agent + "  - { id: g, kind: gate, gate: plan }\n  - { id: h, kind: gate, gate: feature, reruns: g }\n", "must be an agent or loop node before it"},
		"a gate that re-runs an exec node": {agent + "  - { id: e, kind: exec, run: [echo] }\n  - { id: g, kind: gate, gate: plan, reruns: e }\n", "must be an agent or loop node before it"},
		"an unknown approval point":        {"  - { id: a, kind: exec, run: [echo] }\n  - { id: g, kind: gate, gate: ship }\n", bySchema},
		"exec without a command":           {"  - { id: a, kind: exec }\n", bySchema},
		"agent with a command":             {"  - { id: a, kind: agent, role: planner, prompt: p.md, run: [echo] }\n", bySchema},
		"a boolean as a command":           {"  - { id: a, kind: exec, run: [true] }\n", bySchema}, // YAML reads true as a boolean; write "true"
		"a prompt outside the realm":       {"  - { id: a, kind: agent, role: planner, prompt: ../secrets.md }\n", "inside the realm"},
		"an absolute prompt path":          {"  - { id: a, kind: agent, role: planner, prompt: /etc/passwd }\n", "inside the realm"},
		"a timeout in words":               {"  - { id: a, kind: exec, run: [echo], timeout: 5 minutes }\n", bySchema},
		"no nodes":                         {"  []\n", bySchema},
		"a zero timeout":                   {"  - { id: a, kind: exec, run: [echo], timeout: 0s }\n", bySchema},
		"a repo that climbs":               {"  - { id: a, kind: exec, run: [echo], repo: ../x }\n", bySchema},
		"a merge without checks":           {"  - { id: m, kind: merge, repo: repos/app }\n", bySchema},
		"a merge without a repo":           {"  - { id: m, kind: merge, checks: [unit] }\n", bySchema},
		"a merge of the project itself":    {"  - { id: m, kind: merge, repo: ., checks: [unit] }\n", "must be a child"},
		"a pointer for the project itself": {"  - { id: p, kind: pointer, repo: . }\n", "must be a child"},
		"a generated file that climbs":     {"  - { id: p, kind: pointer, repo: repos/app, generated: [../REPOS.md] }\n", "inside the umbrella"},
	}
	for name, c := range cases {
		_, err := ParseGraph("graph.yaml", []byte(head+c.nodes))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error containing %q", name, err, c.want)
		}
	}
}

func TestGraphSchemaKnowsEveryApprovalPoint(t *testing.T) {
	for _, g := range gungnir.Gates() {
		node := "  - { id: a, kind: agent, role: planner, prompt: p.md, input: [rejection], output: ygg.plan/v1 }\n"
		if g == gungnir.GateUI {
			node = "  - { id: a, kind: agent, role: planner, prompt: p.md, scratch: true, input: [design_input, rejection], output: ygg.ui/v1 }\n"
		}
		y := "name: toy\nversion: 1.0.0\nschema: 2\nnodes:\n" + node + "  - { id: g, kind: gate, gate: " + string(g) + " }\n"
		_, err := ParseGraph("graph.yaml", []byte(y))
		if g == gungnir.GatePartDone { // the schema knows it, and the rule that no graph places it refuses it after that
			if err == nil || !strings.Contains(err.Error(), "no graph places it") {
				t.Errorf("gate %s: %v, want the refusal of a gate that is Odin's own", g, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("gate %s: %v", g, err)
		}
	}
}

// The UI gate shows a UI design's prototypes (spec §7.1), so the node it re-runs answers with one.
func TestTheUIGateReRunsAUIDesign(t *testing.T) {
	const head = "name: toy\nversion: 1.0.0\nschema: 2\nnodes:\n  - { id: ui-design, kind: agent, role: planner, prompt: p.md, scratch: true, input: [design_input, rejection], output: ygg.ui/v1 }\n" +
		"  - { id: plan, kind: agent, role: planner, prompt: p.md, scratch: true, input: [rejection], output: ygg.plan/v1 }\n"
	if g, err := ParseGraph("graph.yaml", []byte(head+"  - { id: ui-gate, kind: gate, gate: ui, reruns: ui-design }\n")); err != nil || g.Nodes[2].Reruns != "ui-design" {
		t.Errorf("a UI gate after a UI design: %v", err)
	}
	// Without reruns it would re-run the plan, which designs no screen.
	_, err := ParseGraph("graph.yaml", []byte(head+"  - { id: ui-gate, kind: gate, gate: ui }\n"))
	if err == nil || !strings.Contains(err.Error(), "ui-gate") || !strings.Contains(err.Error(), "ygg.ui/v1") {
		t.Errorf("a UI gate that re-runs the plan: %v, want a refusal that names ygg.ui/v1", err)
	}
}

const treeGraph = `
name: toy
version: 2.0.0
schema: 2
nodes:
  - { id: build, kind: agent, role: implementer, prompt: p.md, repo: repos/app, input: [rejection], output: ygg.implement/v1 }
  - { id: test, kind: exec, run: [go, test, ./...], repo: repos/app }
  - { id: index, kind: exec, run: [make-index], repo: . }
  - { id: merge-gate, kind: gate, gate: merge }
  - { id: merge, kind: merge, repo: repos/app, checks: [unit] }
  - { id: pointer-gate, kind: gate, gate: pointer }
  - { id: pointer, kind: pointer, repo: repos/app, checks: [unit], acceptance: [e2e], generated: [REPOS.md] }
`

func TestParseGraphMergeAndPointerNodes(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(treeGraph))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if got := g.Nodes[3].Reruns; got != "build" {
		t.Errorf("merge-gate reruns %q, want build (the nearest agent node; a rejection's reason is an agent's input)", got)
	}
	m, p := g.Nodes[4], g.Nodes[6]
	if m.Kind != KindMerge || m.Repo != "repos/app" || len(m.Checks) != 1 {
		t.Errorf("merge = %+v", m)
	}
	if p.Kind != KindPointer || p.Acceptance[0] != "e2e" || p.Generated[0] != "REPOS.md" {
		t.Errorf("pointer = %+v", p)
	}
	if g.Nodes[2].Repo != "." {
		t.Errorf("index runs in %q, want . (the project umbrella)", g.Nodes[2].Repo)
	}
}

func TestLoadPack(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "pack.yaml"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("name: toy\nversion: 0.1.0\ngraph: graph.yaml\nchecks:\n  unit: [go, test, ./...]\n")
	p, err := LoadPack(dir)
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if p.Graph != "graph.yaml" || len(p.Checks["unit"]) != 3 {
		t.Errorf("got %+v", p)
	}
	if err := os.MkdirAll(filepath.Join(dir, "templates", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"LICENSE", "README.md"} {
		if err := os.WriteFile(filepath.Join(dir, "templates", "app", f), []byte(f+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(leaves("templates/app", "LICENSE, README.md"))
	if p, err = LoadPack(dir); err != nil {
		t.Fatalf("LoadPack() with leaves = %v", err)
	}
	if l := p.Leaves["repos/app"]; l.Template != "templates/app" || len(l.FirstCommit) != 2 || l.Description != "the toy app" {
		t.Errorf("leaves = %+v", p.Leaves)
	}
	for name, s := range map[string]string{
		"a graph outside the realm": "name: toy\nversion: 0.1.0\ngraph: ../graph.yaml\n",
		"no version":                "name: toy\ngraph: graph.yaml\n",
		"an unknown field":          "name: toy\nversion: 0.1.0\ngraph: graph.yaml\nhooks: [x]\n",
		"a template outside":        leaves("../templates/app", "LICENSE"),
		"a missing first file":      leaves("templates/app", "NOTICE"),
		"a first file that climbs":  leaves("templates/app", "../../pack.yaml"),
		"an empty first commit":     "name: toy\nversion: 0.1.0\ngraph: graph.yaml\nleaves:\n  repos/app: { description: x, template: templates/app, first_commit: [] }\n",
		"a leaf path that climbs":   "name: toy\nversion: 0.1.0\ngraph: graph.yaml\nleaves:\n  ../app: { description: x, template: templates/app, first_commit: [LICENSE] }\n",
	} {
		write(s)
		if _, err := LoadPack(dir); err == nil {
			t.Errorf("%s: LoadPack() = nil error", name)
		}
	}
}

// leaves returns a pack.yaml with one leaf, repos/app, made from template with the given first files.
func leaves(template, first string) string {
	return "name: toy\nversion: 0.1.0\ngraph: graph.yaml\nleaves:\n  repos/app: { description: the toy app, template: " +
		template + ", first_commit: [" + first + "] }\n"
}

func TestAgentNodesNameTheirSkills(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(`
name: s
version: 1.0.0
schema: 2
nodes:
  - { id: spec, kind: agent, role: planner, prompt: p.md, skills: [google-dev-docs, asd-ste100], output: ygg.spec/v1 }
`))
	if err != nil || len(g.Nodes[0].Skills) != 2 || g.Nodes[0].Skills[1] != "asd-ste100" {
		t.Fatalf("ParseGraph() = %+v, %v", g, err)
	}
	for name, node := range map[string]string{
		"a skill twice":      "{ id: a, kind: agent, role: r, prompt: p.md, skills: [x-y, x-y], output: ygg.plan/v1 }",
		"a skill with a dot": "{ id: a, kind: agent, role: r, prompt: p.md, skills: [../x], output: ygg.plan/v1 }",
		"skills on an exec":  "{ id: a, kind: exec, run: [true], skills: [x] }",
	} {
		if _, err := ParseGraph("graph.yaml", []byte("name: s\nversion: 1.0.0\nschema: 2\nnodes:\n  - "+node+"\n")); err == nil || !strings.Contains(err.Error(), "jsonschema validation failed") {
			t.Errorf("%s: ParseGraph() = %v, want a schema error", name, err)
		}
	}
}

const loopGraph = `
name: loopy
version: 1.0.0
schema: 2
nodes:
  - id: build
    kind: loop
    repo: repos/app
    role: implementer
    prompt: prompts/build.md
    input: [rejection]
    output: ygg.implement/v1
    skills: [ponytail-review]
    max_turns: 60
    timeout: 20m
    checks: [vet, test]
    reviewers:
      - { id: spec, role: reviewer, prompt: prompts/review-spec.md, max_turns: 20, timeout: 10m, output: ygg.review/v1 }
      - { id: quality, role: reviewer, prompt: prompts/review-quality.md, skills: [ponytail-review], output: ygg.review/v1 }
  - { id: feature-gate, kind: gate, gate: feature }
`

func TestParseGraphLoopNodes(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(loopGraph))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	n := g.Nodes[0]
	if n.Kind != KindLoop || n.Attempts != DefaultAttempts || DefaultAttempts != 3 || !slices.Equal(n.Checks, []string{"vet", "test"}) ||
		len(n.Reviewers) != 2 || n.Reviewers[1].ID != "quality" || time.Duration(n.Reviewers[0].Timeout) != 10*time.Minute ||
		n.SessionKey(n.Reviewers[0]) != "build-spec" {
		t.Errorf("the loop node = %+v", n)
	}
	if g.Nodes[1].Reruns != "build" {
		t.Errorf("the gate after a loop re-runs %q, want build", g.Nodes[1].Reruns)
	}
	g, err = ParseGraph("graph.yaml", []byte(strings.Replace(loopGraph, "    checks: [vet, test]\n", "    checks: [vet, test]\n    attempts: 5\n", 1)))
	if err != nil || g.Nodes[0].Attempts != 5 {
		t.Errorf("attempts: 5: %+v, %v", g.Nodes[0].Attempts, err)
	}
}

func TestParseGraphRefusesLoops(t *testing.T) {
	head := "name: l\nversion: 1.0.0\nschema: 2\nnodes:\n"
	loop := "  - { id: build, kind: loop, repo: repos/app, role: implementer, prompt: p.md, checks: [vet] }\n"
	rev := func(id string) string {
		return "{ id: " + id + ", role: reviewer, prompt: r.md }"
	}
	const bySchema = "jsonschema validation failed"
	cases := map[string]struct{ nodes, want string }{
		"no checks and no reviewers":    {"  - { id: build, kind: loop, repo: repos/app, role: implementer, prompt: p.md }\n", bySchema},
		"no repo":                       {"  - { id: build, kind: loop, role: implementer, prompt: p.md, checks: [vet] }\n", bySchema},
		"no role":                       {"  - { id: build, kind: loop, repo: repos/app, prompt: p.md, checks: [vet] }\n", bySchema},
		"zero attempts":                 {strings.Replace(loop, "checks:", "attempts: 0, checks:", 1), bySchema},
		"eleven attempts":               {strings.Replace(loop, "checks:", "attempts: 11, checks:", 1), bySchema},
		"read_only on a loop":           {strings.Replace(loop, "checks:", "read_only: true, checks:", 1), bySchema},
		"a check twice":                 {strings.Replace(loop, "[vet]", "[vet, vet]", 1), bySchema},
		"an empty checks list":          {strings.Replace(loop, "[vet]", "[]", 1), bySchema},
		"a run on a loop":               {strings.Replace(loop, "checks:", "run: [echo], checks:", 1), bySchema},
		"a loop prompt that climbs":     {strings.Replace(loop, "p.md", "../p.md", 1), "inside the realm"},
		"a reviewer without a role":     {strings.Replace(loop, "checks: [vet]", "reviewers: [{ id: spec, prompt: r.md }]", 1), bySchema},
		"a reviewer that climbs":        {strings.Replace(loop, "checks: [vet]", "reviewers: [{ id: spec, role: reviewer, prompt: ../r.md }]", 1), "inside the realm"},
		"a reviewer twice":              {strings.Replace(loop, "checks: [vet]", "reviewers: ["+rev("spec")+", "+rev("spec")+"]", 1), "used twice"},
		"a reviewer named like a check": {strings.Replace(loop, "checks: [vet]", "checks: [unit], reviewers: ["+rev("unit")+"]", 1), "also the name of a check"},
		"six reviewers":                 {strings.Replace(loop, "checks: [vet]", "reviewers: ["+strings.Join([]string{rev("a"), rev("b"), rev("c"), rev("d"), rev("e"), rev("f")}, ", ")+"]", 1), bySchema},
		"a reviewer key that is a node": {strings.Replace(loop, "checks: [vet]", "reviewers: ["+rev("spec")+"]", 1) + "  - { id: build-spec, kind: exec, run: [echo] }\n", "also a node id"},
		"two loops with one key":        {strings.Replace(loop, "checks: [vet]", "reviewers: ["+rev("b")+"]", 1) + "  - { id: build-b, kind: loop, repo: repos/app, role: implementer, prompt: p.md, reviewers: [" + rev("x") + "] }\n", "also a node id"},
	}
	cases["two loops whose reviewers share a session key"] = struct{ nodes, want string }{
		"  - { id: a, kind: loop, repo: repos/app, role: implementer, prompt: p.md, reviewers: [{ id: b-c, role: reviewer, prompt: r.md }] }\n" +
			"  - { id: a-b, kind: loop, repo: repos/app, role: implementer, prompt: p.md, reviewers: [{ id: c, role: reviewer, prompt: r.md }] }\n",
		"is also loop a's"}
	for name, c := range cases {
		_, err := ParseGraph("graph.yaml", []byte(head+c.nodes))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error containing %q", name, err, c.want)
		}
	}
}

// reviewedScreen is the screen's node of a fanout that reviews: it takes the rejection, where a hold's findings go.
var reviewedScreen = strings.Replace(screenBody, "input: [outline]", "input: [outline, rejection]", 1)

// reviewBody is the review node of a fanout's body: a scratch agent of the role design-reviewer, after the screen's
// node, that reads the screen's answer.
const reviewBody = `{ id: review, kind: agent, scratch: true, role: design-reviewer, prompt: prompts/review.md, input: [outline, screen], output: ygg.ui-review/v1 }`

// reviewedFanout is fanoutGraph with the screen's node and, after it, the given body nodes. fields are the fanout's own.
func reviewedFanout(fields, screen string, more ...string) string {
	g := fanoutGraph("outline", "ygg.ui/v1", fields, screen)
	for _, n := range more {
		g += "      - " + n + "\n"
	}
	return g
}

// A fanout may review each item (change ui-design-quality): its body holds a second node, the review, and reviews
// says how many times one item is reviewed at most.
func TestAFanoutMayReviewEachScreen(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(reviewedFanout("", reviewedScreen, reviewBody)))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	n := g.Nodes[2]
	rv, ok := n.ReviewNode()
	if len(n.Body) != 2 || !ok || rv.ID != "review" || rv.Role != "design-reviewer" || rv.Output != string(ContractUIReview) {
		t.Fatalf("the fanout node = %+v, its review node = %+v, %v", n, rv, ok)
	}
	if DefaultReviews != 2 || MaxReviews != 5 || n.ReviewRounds != DefaultReviews {
		t.Errorf("reviews = %d, want %d when the body holds a review node and the graph sets none", n.ReviewRounds, DefaultReviews)
	}
	if n.Reviews != "" {
		t.Errorf("Reviews = %q: a fanout's reviews is a number, kept in ReviewRounds; Reviews is an agent's", n.Reviews)
	}
	if n.Output != "ygg.ui/v1" || n.Parallel != 1 || n.Attempts != DefaultAttempts {
		t.Errorf("the fanout node = %+v: a review changes no other field", n)
	}
	if !slices.ContainsFunc(g.All(), func(m Node) bool { return m.ID == "review" && m.Role == "design-reviewer" }) {
		t.Errorf("All() does not hold the review node, so its role would not be asked of factory.yaml")
	}
	for v := 0; v <= MaxReviews; v++ {
		g, err := ParseGraph("graph.yaml", []byte(reviewedFanout("\n    reviews: "+strconv.Itoa(v), reviewedScreen, reviewBody)))
		if err != nil || g.Nodes[2].ReviewRounds != v || g.Nodes[2].Reviews != "" {
			t.Errorf("reviews %d: %v, %+v", v, err, g)
		}
	}

	// A fanout with one body node is as before: nothing reviews it, and reviews: 0 says the same.
	for _, fields := range []string{"", "\n    reviews: 0"} {
		g, err := ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", fields, screenBody)))
		if err != nil {
			t.Fatalf("one body node, fields %q: %v", fields, err)
		}
		if _, ok := g.Nodes[2].ReviewNode(); ok || g.Nodes[2].ReviewRounds != 0 || len(g.Nodes[2].Body) != 1 {
			t.Errorf("one body node, fields %q: the fanout node = %+v", fields, g.Nodes[2])
		}
	}

	other := strings.Replace(reviewedScreen, "id: screen", "id: other", 1)
	refused := []struct{ name, graph, want string }{
		{"a review node that is no agent", reviewedFanout("", reviewedScreen, `{ id: review, kind: exec, run: [echo], repo: . }`), "the review node review of the body must be a scratch agent node"},
		{"a review node that is not scratch", reviewedFanout("", reviewedScreen, strings.Replace(reviewBody, "scratch: true", "repo: .", 1)), "the review node review of the body must be a scratch agent node"},
		{"a review node that is first", reviewedFanout("", strings.Replace(reviewBody, "[outline, screen]", "[outline]", 1), reviewedScreen), "is a review node: it must be the last of the two nodes of the body"},
		{"a review node alone", reviewedFanout("", strings.Replace(reviewBody, "[outline, screen]", "[outline]", 1)), "is a review node: it must be the last of the two nodes of the body"},
		{"a second node of another contract", reviewedFanout("", reviewedScreen, other), "the second node of the body, other, is the review node: its output must be ygg.ui-review/v1, not ygg.ui/v1"},
		{"a second node with no output", reviewedFanout("", reviewedScreen, strings.Replace(reviewBody, ", output: ygg.ui-review/v1", "", 1)), "its output must be ygg.ui-review/v1, not nothing"},
		{"three nodes", reviewedFanout("", reviewedScreen, other, reviewBody), "the body of a fanout holds one scratch agent node and, after it, at most one review node; it holds 3 nodes"},
		{"two review nodes", reviewedFanout("", reviewedScreen, reviewBody, strings.Replace(reviewBody, "id: review", "id: again", 1)), "it holds 3 nodes"},
		{"reviews above 5", reviewedFanout("\n    reviews: 6", reviewedScreen, reviewBody), "at '/nodes/2/reviews': maximum: got 6, want 5"},
		{"reviews below 0", reviewedFanout("\n    reviews: -1", reviewedScreen, reviewBody), "at '/nodes/2/reviews': minimum: got -1, want 0"},
		{"reviews in words", reviewedFanout("\n    reviews: two", reviewedScreen, reviewBody), "at '/nodes/2/reviews': got string, want integer"},
		{"reviews and a half", reviewedFanout("\n    reviews: 1.5", reviewedScreen, reviewBody), "at '/nodes/2/reviews': got number, want integer"},
		{"reviews written in base 16", reviewedFanout("\n    reviews: 0x2", reviewedScreen, reviewBody), `reviews "0x2" must be a whole number from 0 to 5`},
		{"reviews with a point", reviewedFanout("\n    reviews: 2.0", reviewedScreen, reviewBody), `reviews "2.0" must be a whole number from 0 to 5`},
		{"reviews in quotes", reviewedFanout("\n    reviews: \"2\"", reviewedScreen, reviewBody), "at '/nodes/2/reviews': got string, want integer"},
		{"reviews with no review node", fanoutGraph("outline", "ygg.ui/v1", "\n    reviews: 2", screenBody), "reviews 2 needs a review node in the body: a scratch agent, after the item's node, whose output is ygg.ui-review/v1"},
		{"a review node that names reviews", reviewedFanout("", reviewedScreen, strings.Replace(reviewBody, "scratch: true", "scratch: true, reviews: screen", 1)), "the review node review reads the answer of screen through its input; it sets no reviews"},
		{"a review that does not read the answer", reviewedFanout("", reviewedScreen, strings.Replace(reviewBody, "[outline, screen]", "[outline]", 1)), "node review: it reviews the answer of screen; declare screen in its input"},
		{"a reviewed screen with no rejection", reviewedFanout("", screenBody, reviewBody), "node screen: a hold of review asks it again with the findings; declare rejection in its input"},
		{"a number as an agent's reviews", "name: fan\nversion: 1.0.0\nschema: 2\nnodes:\n  - { id: a, kind: agent, scratch: true, role: planner, prompt: p.md, reviews: 2, output: ygg.spec/v1 }\n", "at '/nodes/0/reviews': got number, want string"},
	}
	for _, c := range refused {
		if _, err := ParseGraph("graph.yaml", []byte(c.graph)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error naming %q", c.name, err, c.want)
		}
	}
}

// chosenGraph is a graph of schema 2 with a session of every kind: an agent, a fanout's item and review, a loop with
// its reviewers in a foreach body, and one role that roles leaves out. more goes before the nodes.
func chosenGraph(more string) string {
	return "name: toy\nversion: 1.0.0\nschema: 2\n" + more + `nodes:
  - { id: outline, kind: agent, role: planner, prompt: p.md, scratch: true, input: [brief, rejection], output: ygg.ui-outline/v1 }
  - id: ui
    kind: fanout
    over: outline
    assemble: ygg.ui/v1
    nodes:
      - { id: screen, kind: agent, role: designer, prompt: p.md, scratch: true, input: [outline, rejection], output: ygg.ui-screen/v1 }
      - { id: look, kind: agent, role: reviewer, prompt: p.md, scratch: true, input: [outline, screen], output: ygg.ui-review/v1 }
  - { id: plan, kind: agent, role: planner, prompt: p.md, scratch: true, input: [brief, rejection], output: ygg.plan/v1 }
  - { id: ready, kind: tasks, from: plan }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: implement
        kind: loop
        realm: leaf
        role: implementer
        input: [task, open_findings, check_results, rejection]
        output: ygg.implement/v1
        reviewers:
          - { id: quality, role: reviewer, prompt: p.md, input: [task, change], output: ygg.review/v1 }
          - { id: taste, role: judge, prompt: p.md, input: [task, change], output: ygg.review/v1 }
`
}

// choices gives the choice at each step of the nodes, by its name.
func choices(nodes []Node) map[string]*Chosen {
	out := map[string]*Chosen{}
	for _, n := range nodes {
		if n.Kind == KindAgent || n.Kind == KindLoop || n.Choice != nil {
			out[n.ID] = n.Choice
		}
		for _, r := range n.Reviewers {
			out[n.SessionKey(r)] = r.Choice
		}
		maps.Copy(out, choices(n.Body))
	}
	return out
}

func TestRolesOfAGraph(t *testing.T) {
	const roles = "roles:\n  planner: { agent: claude-code, model: opus }\n  implementer: { agent: opencode, model: glimmer-1.5-30b }\n" +
		"  designer: { agent: pi, model: glm-5, reasoning: \"off\" }\n  reviewer: { agent: opencode, model: glm-5, reasoning: medium }\n"
	planner := &Chosen{Choice{Agent: "claude-code", Model: "opus"}, "toy"}
	reviewer := &Chosen{Choice{Agent: "opencode", Model: "glm-5", Reasoning: "medium"}, "toy"}
	want := map[string]*Chosen{
		"outline": planner, "plan": planner, "look": reviewer, "implement-quality": reviewer, "implement-taste": nil,
		"screen":    {Choice{Agent: "pi", Model: "glm-5", Reasoning: "off"}, "toy"},
		"implement": {Choice{Agent: "opencode", Model: "glimmer-1.5-30b"}, "toy"},
	}
	for name, parse := range map[string]func(string, []byte) (*Graph, error){"ParseGraph": ParseGraph, "ParseRunGraph": ParseRunGraph} {
		g, err := parse("graph.yaml", []byte(chosenGraph(roles)))
		if err != nil {
			t.Fatalf("%s() = %v", name, err)
		}
		if got := choices(g.Nodes); !reflect.DeepEqual(got, want) {
			t.Errorf("%s(): the choices are %v, want %v", name, got, want)
		}
		if g, err = parse("graph.yaml", []byte(chosenGraph(""))); err != nil {
			t.Fatalf("%s() = %v", name, err)
		}
		for step, c := range choices(g.Nodes) {
			if c != nil {
				t.Errorf("%s(): a graph without roles has a choice at %s: %v", name, step, c)
			}
		}
		for line, want := range map[string][]string{
			"roles: { reviwer: { agent: pi, model: m } }\n":                     {"graph.yaml", "roles.reviwer", "no step"},
			"roles: { planner: { agent: pi, model: openrouter/z-ai/glm-5 } }\n": {"graph.yaml", "roles.planner.model", `"openrouter/z-ai/glm-5"`, "no place"},
			"roles: { planner: { agent: pi, model: local/q } }\n":               {"roles.planner.model", "no place"},
			"roles: { planner: { agent: pi, model: GLM } }\n":                   {"roles.planner.model", "common name"},
			"roles: { planner: { agent: pi } }\n":                               {"/roles/planner", "model"},
			"roles: { planner: { model: m } }\n":                                {"/roles/planner", "agent"},
			"roles: { planner: { reasoning: high } }\n":                         {"/roles/planner", "agent"},
			"roles: { planner: { agent: pi, model: m, reasoning: max } }\n":     {"/roles/planner/reasoning"},
			"roles: { planner: { agent: pi, model: m, endpoint: home } }\n":     {"/roles/planner", "endpoint"},
			"roles: { planner: { agent: pi, model: m, graph: a/b } }\n":         {"/roles/planner", "graph"},
			"roles: { planner: { agent: Not_A_Name, model: m } }\n":             {"/roles/planner/agent"},
			"roles: {}\n": {"/roles"},
		} {
			_, err := parse("graph.yaml", []byte(chosenGraph(line)))
			refusal(t, name+": "+line, err, want...)
		}
	}
}

// The resolver writes the choice at a step, in the graph that a run keeps. A person says it with roles.
func TestAPersonWritesNoChoiceAtANode(t *testing.T) {
	const choice = ", choice: { agent: pi, model: m, reasoning: low, graph: a/b }"
	at := func(step string) string {
		return strings.Replace(chosenGraph(""), "id: "+step+",", "id: "+step+choice+",", 1)
	}
	inLoop := strings.Replace(chosenGraph(""), "        role: implementer\n", "        role: implementer\n"+strings.Replace(choice, ", ", "        ", 1)+"\n", 1)
	merged := strings.Replace(chosenGraph(""), "id: plan,", "<<: { choice: { agent: pi, model: m, graph: a/b } }, id: plan,", 1)
	for step, text := range map[string]string{
		"plan": at("plan"), "look": at("look"), "implement-quality": at("quality"), "implement": inLoop, "plan, by a merge key": merged,
	} {
		_, err := ParseGraph("graph.yaml", []byte(text))
		name, _, _ := strings.Cut(strings.TrimPrefix(step, "implement-"), ",")
		refusal(t, step+": ParseGraph()", err, "graph.yaml", name, "choice", "roles")
		_, err = ParseGraphPart("graph.yaml", []byte(strings.Replace(text, "schema: 2\n", "schema: 3\nserves: [helheim-go]\n", 1)))
		refusal(t, step+": ParseGraphPart()", err, "graph.yaml", name, "choice", "roles")
		g, err := ParseRunGraph("graph.yaml", []byte(text))
		if err != nil {
			t.Errorf("%s: ParseRunGraph() = %v", step, err)
			continue
		}
		name, _, _ = strings.Cut(step, ",")
		for id, c := range choices(g.Nodes) {
			if (c != nil) != (id == name) || c != nil && (c.Agent != "pi" || c.Model != "m" || c.Graph != "a/b") {
				t.Errorf("%s: ParseRunGraph() has the choice %+v at %s", step, c, id)
			}
		}
	}
	// Two answers for one step: no graph that a run keeps has both.
	_, err := ParseRunGraph("graph.yaml", []byte(strings.Replace(at("plan"), "nodes:\n", "roles: { planner: { agent: pi, model: m } }\nnodes:\n", 1)))
	refusal(t, "roles and a choice", err, "plan", "choice", "roles")
	for name, c := range map[string]string{
		"no graph":     "{ agent: pi, model: m }",
		"no model":     "{ agent: pi, graph: a/b }",
		"an extra key": "{ agent: pi, model: m, graph: a/b, endpoint: home }",
	} {
		_, err := ParseRunGraph("graph.yaml", []byte(strings.Replace(chosenGraph(""), "id: plan,", "id: plan, choice: "+c+",", 1)))
		refusal(t, name, err, "/choice")
	}
	// The model of a choice is held to what a role's is, at a node and at a reviewer: a person may edit a kept graph.
	for model, why := range map[string]string{"openrouter/x": "no place", "GLM": "common name", "-x": "common name"} {
		for _, step := range []string{"plan", "quality"} {
			_, err := ParseRunGraph("graph.yaml", []byte(strings.Replace(at(step), "model: m", "model: "+model, 1)))
			refusal(t, step+" on "+model, err, "graph.yaml", step+": choice.model", `"`+model+`"`, why)
		}
	}
	_, err = ParseRunGraph("graph.yaml", []byte(strings.Replace(chosenGraph(""), "id: ready,", "id: ready"+choice+",", 1)))
	refusal(t, "a node with no session", err, "choice")
}
