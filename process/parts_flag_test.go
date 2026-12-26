package process

import (
	"strings"
	"testing"
)

// The flag parts of a tasks node reaches the flat graph, and a graph without it writes no such key, so its
// fingerprint stays.
func TestTheFlagPartsReachesTheFlatGraph(t *testing.T) {
	const ready = "  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml"
	if strings.Count(software, ready) != 1 {
		t.Fatal("the fixture lost its tasks node")
	}
	flag := func(res *Resolved) bool {
		for _, n := range res.Flat.Nodes {
			if n.ID == "ready" {
				return n.Parts
			}
		}
		t.Fatal("no node ready")
		return false
	}
	plain := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(graphOf("software", "", software))}))
	if flag(plain) || strings.Contains(string(plain.FlatYAML), "parts:") {
		t.Errorf("a graph with no parts has the key:\n%s", plain.FlatYAML)
	}
	asks := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr,
		"voluspa": voluspaOf(graphOf("software", "", strings.Replace(software, ready, ready+", parts: true", 1)))}))
	if !flag(asks) || !strings.Contains(string(asks.FlatYAML), "parts: true") {
		t.Errorf("parts: true is lost:\n%s", asks.FlatYAML)
	}
}
