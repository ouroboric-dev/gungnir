package schema

import (
	"strings"
	"testing"
)

// fanoutGraph builds a graph whose one fanout node takes its fields from the arguments, so each case changes
// only the part it refuses.
func fanoutGraph(over, assemble, parallel, body string) string {
	return `
name: fan
version: 1.0.0
schema: 2
nodes:
  - { id: outline, kind: agent, scratch: true, role: designer, prompt: prompts/outline.md, input: [rejection], output: ygg.spec/v1 }
  - { id: build, kind: exec, run: [echo, hi], repo: . }
  - id: design
    kind: fanout
    over: ` + over + `
    assemble: ` + assemble + parallel + `
    nodes:
      - ` + body + `
`
}

const screenBody = `{ id: screen, kind: agent, scratch: true, role: designer, prompt: prompts/screen.md, input: [outline], output: ygg.ui/v1 }`

func TestFanoutNamesAListAnAssemblyAndOneScratchAgent(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", "", screenBody)))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	n := g.Nodes[2]
	if n.Kind != KindFanout || n.Over != "outline" || n.Assemble != "ygg.ui/v1" || len(n.Body) != 1 {
		t.Fatalf("the fanout node = %+v", n)
	}
	if n.Parallel != 1 {
		t.Errorf("parallel = %d, want 1 when the graph sets none", n.Parallel)
	}
	if n.Output != "ygg.ui/v1" {
		t.Errorf("output = %q, want the assembled contract, so later nodes may take it as input", n.Output)
	}
	g, err = ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", "\n    parallel: 4", screenBody)))
	if err != nil || g.Nodes[2].Parallel != 4 {
		t.Fatalf("parallel 4: %v, %+v", err, g)
	}

	refused := []struct{ name, graph, want string }{
		{"no parallel below 1", fanoutGraph("outline", "ygg.ui/v1", "\n    parallel: 0", screenBody), "parallel"},
		{"over names no node", fanoutGraph("nothing", "ygg.ui/v1", "", screenBody), "over"},
		{"over names a node that is no agent", fanoutGraph("build", "ygg.ui/v1", "", screenBody), "over"},
		{"over names itself", fanoutGraph("design", "ygg.ui/v1", "", screenBody), "over"},
		{"assemble is no contract", fanoutGraph("outline", "ygg.nothing/v1", "", screenBody), "assemble"},
		{"body is not an agent", fanoutGraph("outline", "ygg.ui/v1", "", `{ id: screen, kind: exec, run: [echo], repo: . }`), "body"},
		{"body agent is not scratch", fanoutGraph("outline", "ygg.ui/v1", "", `{ id: screen, kind: agent, role: designer, prompt: prompts/screen.md, repo: ., input: [outline], output: ygg.ui/v1 }`), "scratch"},
		{"body has two nodes", fanoutGraph("outline", "ygg.ui/v1", "", screenBody) + "      - " + strings.Replace(screenBody, "id: screen", "id: other", 1) + "\n", "body"},
	}
	for _, c := range refused {
		if _, err := ParseGraph("graph.yaml", []byte(c.graph)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error naming %q", c.name, err, c.want)
		}
	}
}
