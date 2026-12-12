package process

import (
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// A loop part with scenarios: true becomes a loop node that runs the scenarios that are due (change
// binding-contract-and-scenarios); one without it does not.
func TestALoopUseCarriesScenarios(t *testing.T) {
	res := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspa("software", software)}))
	if loop := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0]; loop.Scenarios {
		t.Errorf("a loop with no scenarios key resolves with Scenarios true")
	}
	scenarios := jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"],
		"timeout: 30m\n", "timeout: 30m\nscenarios: true\n", 1)})
	_, err := Resolve(request("voluspa/software", map[string]tree{"jormungandr": scenarios, "voluspa": voluspa("software", software)}))
	wantErr(t, "a loop that runs the scenarios and does not read them", err, "node implement comes from loop jormungandr/implement", "declares the input scenarios")
	scenarios = scenarios.with(tree{"loops/implement/loop.yaml": strings.Replace(scenarios["loops/implement/loop.yaml"],
		"input: [task, ", "input: [task, scenarios, ", 1)})
	res = mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": scenarios, "voluspa": voluspa("software", software)}))
	if loop := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0]; !loop.Scenarios {
		t.Errorf("the loop use resolves with Scenarios false, want true")
	}
}

// scenariosLoop is the implement loop of jormungandr running the scenarios, with its parameter scenarios-timeout,
// which sets the loop's scenarios_timeout.
var scenariosLoop = jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(strings.Replace(jormungandr["loops/implement/loop.yaml"],
	"timeout: 30m\n", "timeout: 30m\nscenarios: true\n", 1), "input: [task, ", "input: [task, scenarios, ", 1) +
	"  scenarios-timeout: { kind: duration, default: 15m, sets: scenarios_timeout }\n"})

// A graph parameter reaches a loop's scenarios_timeout through the loop part's own parameter (CS-T11c):
// tasks.implement.scenarios-timeout sets the parameter scenarios-timeout of the loop implement, which sets
// scenarios_timeout. The run's value wins over the graph's default, and the loop's default holds with no graph
// parameter.
func TestAGraphParameterSetsALoopsScenariosTimeout(t *testing.T) {
	last := func(res *Resolved) schema.Node { return res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0] }
	res := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": scenariosLoop, "voluspa": voluspa("software", software)}))
	if got := last(res).ScenariosTimeout; got != schema.Duration(15*time.Minute) {
		t.Errorf("the loop's default: ScenariosTimeout = %v, want 15m", time.Duration(got))
	}
	graph := voluspaOf(graphOf("software", "params:\n  scenarios-timeout: { kind: duration, default: 25m, sets: tasks.implement.scenarios-timeout }\n", software))
	req := request("voluspa/software", map[string]tree{"jormungandr": scenariosLoop, "voluspa": graph})
	if got := last(mustResolve(t, req)).ScenariosTimeout; got != schema.Duration(25*time.Minute) {
		t.Errorf("the graph's default: ScenariosTimeout = %v, want 25m", time.Duration(got))
	}
	req.Run = map[string]string{"scenarios-timeout": "40m"}
	if got := last(mustResolve(t, req)).ScenariosTimeout; got != schema.Duration(40*time.Minute) {
		t.Errorf("the run's value: ScenariosTimeout = %v, want 40m", time.Duration(got))
	}
}

// A graph parameter sets an inline leaf loop's scenarios_timeout (schema.GraphSetFields), only on a loop that runs
// the scenarios.
func TestAGraphParameterSetsAnInlineLoopsScenariosTimeout(t *testing.T) {
	body := func(loop string) string {
		return strings.Replace(software, "      - id: implement\n        loop: jormungandr/implement\n",
			"      - { id: implement, kind: loop, realm: leaf, role: implementer, "+loop+"input: [task, scenarios, refusal], output: ygg.implement/v1 }\n", 1)
	}
	head := "params:\n  scenarios-timeout: { kind: duration, default: 25m, sets: tasks.implement.scenarios_timeout }\n"
	res := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(graphOf("software", head, body("scenarios: true, ")))}))
	if got := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0].ScenariosTimeout; got != schema.Duration(25*time.Minute) {
		t.Errorf("ScenariosTimeout = %v, want 25m", time.Duration(got))
	}
	_, err := Resolve(request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(graphOf("software", head, body("")))}))
	wantErr(t, "an inline loop that runs no scenarios", err, "scenarios_timeout")
	// A field is written or set, never both (spec §3.5): a written zero is refused, so it can't pass for unset.
	_, err = Resolve(request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(graphOf("software", head, body("scenarios: true, scenarios_timeout: 0m, ")))}))
	wantErr(t, "an inline loop that writes a zero and a parameter that sets it", err, "scenarios_timeout")
	_, err = Resolve(request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(graphOf("software", head, body("scenarios: true, scenarios_timeout: 20m, ")))}))
	wantErr(t, "an inline loop that writes it and a parameter that sets it", err, "node implement writes scenarios_timeout")
}
