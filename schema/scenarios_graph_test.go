package schema

import (
	"slices"
	"strings"
	"testing"
	"time"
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

// A loop that runs the scenarios bounds the rung by scenarios_timeout, a duration in the form of its timeout; unset,
// it is DefaultScenariosTimeout (change binding-contract-and-scenarios, CS-T11c). Only a loop of the task's leaf with
// scenarios: true takes the key, and a zero or negative duration is refused, as timeout's is.
func TestALeafLoopTakesScenariosTimeout(t *testing.T) {
	if DefaultScenariosTimeout != Duration(15*time.Minute) {
		t.Errorf("DefaultScenariosTimeout = %v, want 15m", time.Duration(DefaultScenariosTimeout))
	}
	g, err := ParseGraph("graph.yaml", scenariosBody("scenarios: true, scenarios_timeout: 20m, input: [task, scenarios], output: ygg.implement/v1"))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if got := g.Nodes[3].Body[0].ScenariosTimeout; got != Duration(20*time.Minute) {
		t.Errorf("the loop's ScenariosTimeout = %v, want 20m", time.Duration(got))
	}
	g, err = ParseGraph("graph.yaml", scenariosBody("scenarios: true, input: [task, scenarios], output: ygg.implement/v1"))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if got := g.Nodes[3].Body[0].ScenariosTimeout; got != DefaultScenariosTimeout {
		t.Errorf("an unset ScenariosTimeout = %v, want DefaultScenariosTimeout", time.Duration(got))
	}
	g, err = ParseGraph("graph.yaml", scenariosBody("input: [task], output: ygg.implement/v1"))
	if err != nil || g.Nodes[3].Body[0].ScenariosTimeout != 0 {
		t.Errorf("a loop that runs no scenarios: %v, ScenariosTimeout %v, want 0", err, g.Nodes[3].Body[0].ScenariosTimeout)
	}
	refused := map[string][]byte{
		"a loop with no scenarios key":   scenariosBody("scenarios_timeout: 20m, input: [task, scenarios], output: ygg.implement/v1"),
		"a loop with scenarios: false":   scenariosBody("scenarios: false, scenarios_timeout: 20m, input: [task, scenarios], output: ygg.implement/v1"),
		"a zero duration":                scenariosBody("scenarios: true, scenarios_timeout: 0m, input: [task, scenarios], output: ygg.implement/v1"),
		"a negative duration":            scenariosBody("scenarios: true, scenarios_timeout: -5m, input: [task, scenarios], output: ygg.implement/v1"),
		"a value that is not a duration": scenariosBody("scenarios: true, scenarios_timeout: soon, input: [task, scenarios], output: ygg.implement/v1"),
		"an agent":                       typed("  - { id: x, kind: agent, role: planner, prompt: x.md, scratch: true, scenarios_timeout: 20m, input: [brief], output: ygg.spec/v1 }\n"),
		"a loop of a repo, outside a foreach": typed("  - { id: implement, kind: loop, repo: repos/app, role: implementer, prompt: i.md, checks: [vet], " +
			"scenarios_timeout: 20m, input: [check_results], output: ygg.implement/v1 }\n"),
		"an agent with scenarios: true": typed("  - { id: x, kind: agent, role: planner, prompt: x.md, scratch: true, scenarios: true, scenarios_timeout: 20m, input: [brief], output: ygg.spec/v1 }\n"),
		"a loop of a repo with scenarios: true": typed("  - { id: implement, kind: loop, repo: repos/app, role: implementer, prompt: i.md, checks: [vet], " +
			"scenarios: true, scenarios_timeout: 20m, input: [check_results], output: ygg.implement/v1 }\n"),
	}
	for name, y := range refused {
		if _, err := ParseGraph("graph.yaml", y); err == nil || !strings.Contains(err.Error(), "scenarios_timeout") {
			t.Errorf("%s: ParseGraph() = %v, want a refusal that names scenarios_timeout", name, err)
		}
	}
	const belongs = "scenarios_timeout bounds the scenarios rung, so only a loop of the task's leaf with scenarios: true takes it"
	for name, c := range map[string]struct {
		graph []byte
		want  string
	}{
		"no scenarios key":                 {refused["a loop with no scenarios key"], "node implement: " + belongs + "; this one is a loop with no scenarios key"},
		"scenarios: false":                 {refused["a loop with scenarios: false"], "node implement: " + belongs + "; this one is a loop with scenarios: false"},
		"an agent":                         {refused["an agent"], "node x: " + belongs + "; this one is an agent"},
		"an agent with scenarios: true":    {refused["an agent with scenarios: true"], "node x: " + belongs + "; this one is an agent"},
		"a repo loop with scenarios: true": {refused["a loop of a repo with scenarios: true"], "node implement: " + belongs + "; this one is a loop with no realm: leaf"},
	} {
		if _, err := ParseGraph("graph.yaml", c.graph); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want %q", name, err, c.want)
		}
	}
	if kind, ok := GraphSetKind("scenarios_timeout"); !ok || kind != ParamDuration {
		t.Errorf("GraphSetKind(scenarios_timeout) = %v, %v, want duration, true", kind, ok)
	}
}

// A loop part takes scenarios_timeout, written or set by a duration parameter, only with scenarios: true. A zero or
// negative is refused.
func TestALoopPartTakesScenariosTimeout(t *testing.T) {
	base := string(part(t, "loop.yaml"))
	l, err := ParseLoop("loop.yaml", []byte(base+"scenarios: true\nscenarios_timeout: 20m\n"))
	if err != nil {
		t.Fatalf("ParseLoop() = %v", err)
	}
	if l.ScenariosTimeout != Duration(20*time.Minute) {
		t.Errorf("ScenariosTimeout = %v, want 20m", time.Duration(l.ScenariosTimeout))
	}
	byParam := base + "  scenarios-timeout: {kind: duration, default: 15m, sets: scenarios_timeout}\nscenarios: true\n"
	if _, err := ParseLoop("loop.yaml", []byte(byParam)); err != nil {
		t.Errorf("a scenarios_timeout set by a parameter: ParseLoop() = %v", err)
	}
	refused := map[string]string{
		"written, with no scenarios key":   base + "scenarios_timeout: 20m\n",
		"written, with scenarios: false":   base + "scenarios: false\nscenarios_timeout: 20m\n",
		"set by a parameter, no scenarios": base + "  scenarios-timeout: {kind: duration, default: 15m, sets: scenarios_timeout}\n",
		"a zero duration":                  base + "scenarios: true\nscenarios_timeout: 0s\n",
		"a negative duration":              base + "scenarios: true\nscenarios_timeout: -1m\n",
		"a parameter of another kind":      base + "  scenarios-timeout: {kind: count, default: 3, min: 1, max: 5, sets: scenarios_timeout}\nscenarios: true\n",
	}
	for name, y := range refused {
		if _, err := ParseLoop("loop.yaml", []byte(y)); err == nil || !strings.Contains(err.Error(), "scenarios_timeout") {
			t.Errorf("%s: ParseLoop() = %v, want a refusal", name, err)
		}
	}
	if _, err := ParseLoop("loop.yaml", []byte(refused["written, with no scenarios key"])); err == nil ||
		!strings.Contains(err.Error(), "loop implement: scenarios_timeout bounds the scenarios rung, so only a loop with scenarios: true takes it; this one is a loop with no scenarios key") {
		t.Errorf("a written scenarios_timeout with no scenarios key: ParseLoop() = %v", err)
	}
	noName := strings.Replace(refused["written, with no scenarios key"], "name: implement\n", "", 1)
	if _, err := ParseLoop("loop.yaml", []byte(noName)); err == nil || strings.Contains(err.Error(), "<nil>") ||
		!strings.Contains(err.Error(), "loop.yaml: a loop with no name: scenarios_timeout bounds the scenarios rung") {
		t.Errorf("a stray scenarios_timeout in a loop with no name: ParseLoop() = %v", err)
	}
}

// The schemas refuse a stray scenarios_timeout on their own, for a reader of the schema that runs no Go: a leaf loop
// node and a loop part take it only with scenarios: true (dependentSchemas). ParseGraph and ParseLoop refuse it first,
// so this validates the documents directly.
func TestTheSchemasRefuseAStrayScenariosTimeout(t *testing.T) {
	for name, c := range map[string]struct {
		schema string
		data   []byte
	}{
		"graph.schema.json, no scenarios key": {"graph.schema.json", scenariosBody("scenarios_timeout: 20m, input: [task, scenarios], output: ygg.implement/v1")},
		"graph.schema.json, scenarios: false": {"graph.schema.json", scenariosBody("scenarios: false, scenarios_timeout: 20m, input: [task, scenarios], output: ygg.implement/v1")},
		"loop.schema.json, no scenarios key":  {"loop.schema.json", append(part(t, "loop.yaml"), "scenarios_timeout: 20m\n"...)},
		"loop.schema.json, scenarios: false":  {"loop.schema.json", append(part(t, "loop.yaml"), "scenarios: false\nscenarios_timeout: 20m\n"...)},
	} {
		doc, err := decodeYAML(name, c.data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := validate(name, c.schema, doc); err == nil {
			t.Errorf("%s: validate() = nil, want a refusal", name)
		}
	}
	for name, c := range map[string]struct {
		schema string
		data   []byte
	}{
		"graph.schema.json": {"graph.schema.json", scenariosBody("scenarios: true, scenarios_timeout: 20m, input: [task, scenarios], output: ygg.implement/v1")},
		"loop.schema.json":  {"loop.schema.json", append(part(t, "loop.yaml"), "scenarios: true\nscenarios_timeout: 20m\n"...)},
	} {
		doc, err := decodeYAML(name, c.data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := validate(name, c.schema, doc); err != nil {
			t.Errorf("%s with scenarios: true: validate() = %v", name, err)
		}
	}
	if _, err := ParseStep("step.yaml", append(part(t, "step.yaml"), "scenarios_timeout: 20m\n"...)); err == nil {
		t.Errorf("a step with scenarios_timeout is read")
	}
}
