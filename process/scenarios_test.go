package process

import (
	"strings"
	"testing"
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
	res = mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": scenarios, "voluspa": voluspa("software", software)}))
	if loop := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0]; !loop.Scenarios {
		t.Errorf("the loop use resolves with Scenarios false, want true")
	}
}
