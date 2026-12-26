package schema

import (
	"strings"
	"testing"
)

// An init node creates repositories only when its graph says so: a graph that says nothing creates none.
func TestOnlyAnInitNodeThatSaysSoCreatesRepositories(t *testing.T) {
	node := func(more string) []byte {
		return typed("  - { id: leaves, kind: init, from: docs/leaves.yaml" + more + " }\n")
	}
	for more, want := range map[string]bool{"": false, ", creates: true": true, ", creates: false": false} {
		g, err := ParseGraph("graph.yaml", node(more))
		if err != nil {
			t.Errorf("init%s: ParseGraph() = %v", more, err)
			continue
		}
		if got := g.Nodes[0].Creates; got != want {
			t.Errorf("init%s: Creates = %v, want %v", more, got, want)
		}
		part := strings.Replace(string(node(more)), "schema: 2\n", "schema: 3\nserves: [helheim-go]\n", 1)
		p, err := ParseGraphPart("graph.yaml", []byte(part))
		if err != nil {
			t.Errorf("init%s: ParseGraphPart() = %v", more, err)
		} else if got := p.Nodes[0].Creates; got != want {
			t.Errorf("init%s: a part's Creates = %v, want %v", more, got, want)
		}
	}
	for _, more := range []string{`, creates: "true"`, ", creates: 1", ", creates: [repos/api]"} {
		if _, err := ParseGraph("graph.yaml", node(more)); err == nil {
			t.Errorf("init%s: ParseGraph() passes", more)
		}
	}

	// Every other kind refuses the key, and says where it belongs, in the body of a foreach too.
	for _, kind := range []NodeKind{KindExec, KindAgent, KindGate, KindMerge, KindPointer, KindLoop, KindForeach, KindFanout,
		KindPublish, KindTasks, KindGrade} {
		for _, value := range []string{"true", "false"} {
			_, err := ParseGraph("graph.yaml", typed("  - { id: other, kind: "+string(kind)+", creates: "+value+" }\n"))
			if err == nil || !strings.Contains(err.Error(), "node other: "+createsBelong) || !strings.Contains(err.Error(), string(kind)) {
				t.Errorf("%s with creates: %s: ParseGraph() = %v, want it to say %q", kind, value, err, createsBelong)
			}
		}
	}
	body := "  - id: each\n    kind: foreach\n    over: tasks\n    nodes:\n      - { id: land, kind: merge, realm: leaf, creates: true }\n"
	if _, err := ParseGraph("graph.yaml", typed(body)); err == nil || !strings.Contains(err.Error(), "node land: "+createsBelong) {
		t.Errorf("a merge in a body: ParseGraph() = %v, want it to say %q", err, createsBelong)
	}
}

// No parameter turns it on: what creates a repository stands in the graph itself.
func TestNoParameterSetsCreates(t *testing.T) {
	part := "name: g\nversion: 1.0.0\nschema: 3\nserves: [helheim-go]\nparams:\n  new: {kind: count, default: 1, sets: leaves.creates}\n" +
		"nodes:\n  - { id: leaves, kind: init, from: docs/leaves.yaml }\n"
	if _, err := ParseGraphPart("graph.yaml", []byte(part)); err == nil || !strings.Contains(err.Error(), "creates") {
		t.Errorf("ParseGraphPart() = %v, want a refusal that names creates", err)
	}
}
