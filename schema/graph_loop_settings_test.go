package schema

import "testing"

func TestGraphLoopSettings(t *testing.T) {
	graph := func(loopKeys, agentKeys string) string {
		return "name: g\nversion: 1.0.0\nschema: 2\nnodes:\n" +
			"  - { id: plan, kind: agent, role: planner, prompt: p.md, repo: repos/app, output: ygg.plan/v1" + agentKeys + " }\n" +
			"  - id: tasks\n    kind: foreach\n    over: tasks\n    nodes:\n" +
			"      - { id: implement, kind: loop, realm: leaf, role: implementer, input: [rejection], output: ygg.implement/v1" + loopKeys + " }\n"
	}
	tests := []struct {
		name, loop, agent string
		ok                bool
		full, when        string
		first             bool
	}{
		{name: "none", ok: true},
		{name: "full last", loop: ", full: last", ok: true, full: "last"},
		{name: "full task", loop: ", full: task", ok: true, full: "task"},
		{name: "full all", loop: ", full: all"},
		{name: "full 1", loop: ", full: 1"},
		{name: "full true", loop: ", full: true"},
		{name: "when last-task", loop: ", when: last-task", ok: true, when: "last-task"},
		{name: "agent when last-task", agent: ", when: last-task"},
		{name: "loop when ui-realm", loop: ", when: ui-realm"},
		{name: "checks_first true", loop: ", checks_first: true", ok: true, first: true},
		{name: "checks_first false", loop: ", checks_first: false", ok: true},
		{name: "checks_first yes", loop: ", checks_first: yes"},
		{name: "checks_first string", loop: `, checks_first: "true"`},
		{name: "checks_first 1", loop: ", checks_first: 1"},
		{name: "ui-realm agent needs spec", agent: ", scratch: true, when: ui-realm"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g, err := ParseGraph("graph.yaml", []byte(graph(tt.loop, tt.agent)))
			if !tt.ok {
				if err == nil {
					t.Fatal("ParseGraph() accepted the graph")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseGraph() = %v", err)
			}
			n := g.Nodes[1].Body[0]
			if n.Full != tt.full || n.When != tt.when || n.ChecksFirst != tt.first {
				t.Errorf("loop = full %q when %q checks_first %v", n.Full, n.When, n.ChecksFirst)
			}
		})
	}
}
