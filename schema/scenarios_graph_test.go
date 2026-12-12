package schema

import (
	"slices"
	"strings"
	"testing"
)

// scenariosBody is a graph whose foreach body holds a leaf loop; loop is the loop's own keys after its id.
func scenariosBody(loop string) []byte {
	return typed("  - { id: plan, kind: agent, role: planner, prompt: p.md, scratch: true, input: [rejection, refusal], output: ygg.plan/v1 }\n" +
		"  - { id: ready, kind: tasks, from: plan, back_to: plan }\n  - { id: plan-gate, kind: gate, gate: plan }\n" +
		"  - id: tasks\n    kind: foreach\n    over: tasks\n    nodes:\n" +
		"      - { id: implement, kind: loop, realm: leaf, role: implementer, " + loop + " }\n")
}

// A loop of a task's leaf may run the scenarios that are due (change binding-contract-and-scenarios): scenarios: true.
// No other node takes the key.
func TestALeafLoopTakesScenarios(t *testing.T) {
	g, err := ParseGraph("graph.yaml", scenariosBody("scenarios: true, input: [task, scenarios], output: ygg.implement/v1"))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if loop := g.Nodes[3].Body[0]; !loop.Scenarios {
		t.Errorf("the loop's Scenarios = false, want true")
	}
	if g, err := ParseGraph("graph.yaml", scenariosBody("input: [task], output: ygg.implement/v1")); err != nil || g.Nodes[3].Body[0].Scenarios {
		t.Errorf("a loop with no scenarios key: %v", err)
	}
	// The loop's implementer sees what the loop is checked on: a loop that runs the scenarios declares them. A loop may
	// read them without running them.
	if _, err := ParseGraph("graph.yaml", scenariosBody("scenarios: true, input: [task], output: ygg.implement/v1")); err == nil ||
		!strings.Contains(err.Error(), "node implement: scenarios: true runs the task's scenarios, so the loop declares the input scenarios, which its implementer reads") {
		t.Errorf("a loop that runs the scenarios and does not read them: ParseGraph() = %v", err)
	}
	if _, err := ParseGraph("graph.yaml", scenariosBody("input: [task, scenarios], output: ygg.implement/v1")); err != nil {
		t.Errorf("a loop that reads the scenarios and does not run them: ParseGraph() = %v", err)
	}
	refused := map[string][]byte{
		"an agent": typed("  - { id: x, kind: agent, role: planner, prompt: x.md, scratch: true, scenarios: true, input: [brief], output: ygg.spec/v1 }\n"),
		"a loop of a repo, outside a foreach": typed("  - { id: implement, kind: loop, repo: repos/app, role: implementer, prompt: i.md, checks: [vet], " +
			"scenarios: true, input: [check_results], output: ygg.implement/v1 }\n"),
		"a value that is not a boolean": scenariosBody("scenarios: yes please, input: [task, scenarios], output: ygg.implement/v1"),
	}
	for name, y := range refused {
		if _, err := ParseGraph("graph.yaml", y); err == nil || !strings.Contains(err.Error(), "scenarios") {
			t.Errorf("%s: ParseGraph() = %v, want a refusal that names scenarios", name, err)
		}
	}
}

// A loop part takes scenarios: true, and a step does not.
func TestALoopPartTakesScenarios(t *testing.T) {
	base := string(part(t, "loop.yaml"))
	l, err := ParseLoop("loop.yaml", []byte(base+"scenarios: true\n"))
	if err != nil {
		t.Fatalf("ParseLoop() = %v", err)
	}
	if !l.Scenarios {
		t.Errorf("Scenarios = false, want true")
	}
	if l, err := ParseLoop("loop.yaml", []byte(base)); err != nil || l.Scenarios {
		t.Errorf("a loop with no scenarios key: %v, %+v", err, l)
	}
	if _, err := ParseLoop("loop.yaml", []byte(base+"scenarios: 1\n")); err == nil {
		t.Errorf("a scenarios that is not a boolean is read")
	}
	if _, err := ParseStep("step.yaml", append(part(t, "step.yaml"), "scenarios: true\n"...)); err == nil {
		t.Errorf("a step with scenarios: true is read")
	}
}

// The task's scenarios, the feature files its task names, are a source only for a loop and its reviewers, as the
// captured screens are. The binding contract is no built-in source: it is the output of the contract node, which a
// node reads by its id (stage 1 of the change).
func TestOnlyALoopAndItsReviewersReadTheScenarios(t *testing.T) {
	for name, loop := range map[string]string{
		"the implementer":            "input: [task, scenarios], output: ygg.implement/v1",
		"the loop and the reviewers": "input: [task, scenarios], output: ygg.implement/v1, reviewers: [{ id: r, role: reviewer, prompt: r.md, input: [change, scenarios], output: ygg.review/v1 }]",
	} {
		if _, err := ParseGraph("graph.yaml", scenariosBody(loop)); err != nil {
			t.Errorf("%s: ParseGraph() = %v", name, err)
		}
	}
	other := "  - { id: x, kind: agent, role: planner, prompt: x.md, scratch: true, input: [scenarios], output: ygg.spec/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(other)); err == nil || !strings.Contains(err.Error(), "node x: input scenarios is a source only for a loop and its reviewers") {
		t.Errorf("an agent reading scenarios: ParseGraph() = %v", err)
	}
	if !slices.Contains(BuiltinSources(), SourceScenarios) || SourceScenarios != "scenarios" {
		t.Errorf("BuiltinSources() = %v, want it to hold scenarios", BuiltinSources())
	}
	if slices.Contains(BuiltinSources(), "contract") {
		t.Errorf("BuiltinSources() = %v: contract is the contract node's output, no built-in source", BuiltinSources())
	}
	contract := "  - { id: contract, kind: agent, role: planner, prompt: c.md, scratch: true, input: [brief], output: ygg.contract/v1 }\n" +
		"  - { id: plan, kind: agent, role: planner, prompt: p.md, scratch: true, input: [contract], output: ygg.plan/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(contract)); err != nil {
		t.Errorf("a plan that reads the node contract: ParseGraph() = %v", err)
	}
	if _, err := ParseGraph("graph.yaml", typed("  - { id: scenarios, kind: agent, role: planner, prompt: s.md, scratch: true, input: [brief], output: ygg.scenarios/v1 }\n")); err == nil ||
		!strings.Contains(err.Error(), "node scenarios: the id is a built-in source's name") {
		t.Errorf("a node named scenarios: ParseGraph() = %v", err)
	}
}

// The step patterns of the web leaf's realm are a source only for the scenarios step: an agent whose output is
// ygg.scenarios/v1.
func TestOnlyTheScenariosStepReadsTheStepPatterns(t *testing.T) {
	ok := "  - { id: write-scenarios, kind: agent, role: planner, prompt: s.md, scratch: true, input: [brief, scenario_steps], output: ygg.scenarios/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(ok)); err != nil {
		t.Errorf("the scenarios step: ParseGraph() = %v", err)
	}
	const want = "input scenario_steps is a source only for an agent whose output is ygg.scenarios/v1"
	refused := map[string]struct {
		graph []byte
		who   string
	}{
		"an agent of another output": {typed("  - { id: x, kind: agent, role: planner, prompt: x.md, scratch: true, input: [scenario_steps], output: ygg.spec/v1 }\n"), "node x: "},
		"a loop":                     {scenariosBody("input: [task, scenario_steps], output: ygg.implement/v1"), "node implement: "},
		"a loop's reviewer": {scenariosBody("input: [task], output: ygg.implement/v1, reviewers: [{ id: r, role: reviewer, prompt: r.md, input: [scenario_steps], output: ygg.review/v1 }]"),
			"node implement: reviewer r: "},
	}
	for name, c := range refused {
		if _, err := ParseGraph("graph.yaml", c.graph); err == nil || !strings.Contains(err.Error(), c.who+want) {
			t.Errorf("%s: ParseGraph() = %v, want %q", name, err, c.who+want)
		}
	}
	if !slices.Contains(BuiltinSources(), SourceScenarioSteps) || SourceScenarioSteps != "scenario_steps" {
		t.Errorf("BuiltinSources() = %v, want it to hold scenario_steps", BuiltinSources())
	}
}
