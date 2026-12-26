package schema

import (
	"strings"
	"testing"
)

func TestTasksNodeAsksForParts(t *testing.T) {
	tasks := func(more string) string {
		return planNode + "  - { id: ready, kind: tasks, from: plan" + more + " }\n"
	}
	head := strings.ReplaceAll(planNode, ", input: [proposal]", "")
	for more, want := range map[string]bool{"": false, ", parts: true": true, ", parts: false": false} {
		g, err := ParseGraph("graph.yaml", typed(strings.Replace(tasks(more), planNode, head, 1)))
		if err != nil {
			t.Errorf("tasks%s: ParseGraph() = %v", more, err)
			continue
		}
		if got := g.Nodes[len(g.Nodes)-1].Parts; got != want {
			t.Errorf("tasks%s: Parts = %v, want %v", more, got, want)
		}
	}
	for _, more := range []string{`, parts: "true"`, ", parts: 1", ", parts: [repos/api]"} {
		if _, err := ParseGraph("graph.yaml", typed(strings.Replace(tasks(more), planNode, head, 1))); err == nil {
			t.Errorf("tasks%s: ParseGraph() passes", more)
		}
	}

	// Every other kind refuses the key, and says where it belongs. The node need not be right in any other way.
	for _, kind := range []NodeKind{KindExec, KindAgent, KindGate, KindMerge, KindPointer, KindLoop, KindForeach, KindFanout,
		KindPublish, KindInit, KindGrade} {
		for _, value := range []string{"true", "false"} {
			_, err := ParseGraph("graph.yaml", typed("  - { id: other, kind: "+string(kind)+", parts: "+value+" }\n"))
			if err == nil || !strings.Contains(err.Error(), "node other: "+partsBelong) || !strings.Contains(err.Error(), string(kind)) {
				t.Errorf("%s with parts: %s: ParseGraph() = %v, want it to say %q", kind, value, err, partsBelong)
			}
		}
	}

	// In the body of a foreach too.
	body := "  - id: each\n    kind: foreach\n    over: tasks\n    nodes:\n      - { id: land, kind: merge, realm: leaf, parts: true }\n"
	if _, err := ParseGraph("graph.yaml", typed(body)); err == nil || !strings.Contains(err.Error(), "node land: "+partsBelong) {
		t.Errorf("a merge in a body: ParseGraph() = %v, want it to say %q", err, partsBelong)
	}
}
