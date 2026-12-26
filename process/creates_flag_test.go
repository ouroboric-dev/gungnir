package process

import (
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

// The key creates of an init node reaches the flat graph, which Odin runs, and a graph without it writes no such key, so
// its fingerprint stays.
func TestTheKeyCreatesReachesTheFlatGraph(t *testing.T) {
	const gate = "  - { id: plan-gate, kind: gate"
	if strings.Count(software, gate) != 1 {
		t.Fatal("the fixture lost its plan gate")
	}
	for more, want := range map[string]bool{"": false, ", creates: false": false, ", creates: true": true} {
		graph := strings.Replace(software, gate, "  - { id: leaves, kind: init, from: docs/leaves.yaml"+more+" }\n"+gate, 1)
		res := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(graphOf("software", "", graph))}))
		found := false
		for _, n := range res.Flat.Nodes {
			if n.Kind == schema.KindInit {
				found = true
				if n.Creates != want {
					t.Errorf("init%s: Creates = %v, want %v", more, n.Creates, want)
				}
			}
		}
		if got := strings.Contains(string(res.FlatYAML), "creates: true"); !found || got != want {
			t.Errorf("init%s: the flat graph is\n%s", more, res.FlatYAML)
		}
		if more == "" && strings.Contains(string(res.FlatYAML), "creates") {
			t.Errorf("a graph with no such key has it:\n%s", res.FlatYAML)
		}
	}
}
