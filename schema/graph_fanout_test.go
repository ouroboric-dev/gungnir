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

func TestFanoutAllowsAttemptsLikeAnAgent(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", "\n    attempts: 5", screenBody)))
	if err != nil || g.Nodes[2].Attempts != 5 {
		t.Fatalf("attempts 5: %v, %+v", err, g)
	}
	g, err = ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", "", screenBody)))
	if err != nil || g.Nodes[2].Attempts != DefaultAttempts {
		t.Errorf("attempts unset: %v, %+v, want DefaultAttempts", err, g.Nodes[2])
	}
	for _, bad := range []string{"0", "11"} {
		if _, err := ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", "\n    attempts: "+bad, screenBody))); err == nil || !strings.Contains(err.Error(), "attempts") {
			t.Errorf("attempts %s: ParseGraph() = %v, want an error naming attempts", bad, err)
		}
	}
}

// publishAfter adds a publish of the fanout to a graph built by fanoutGraph.
func publishAfter(graph string) string {
	return graph + "  - { id: ui-docs, kind: publish, from: design, to: docs }\n"
}

func TestAPublishMayTakeTheOutputOfAFanout(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(publishAfter(fanoutGraph("outline", "ygg.ui/v1", "", screenBody))))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if pub := g.Nodes[3]; pub.Kind != KindPublish || pub.From != "design" {
		t.Errorf("publish = %+v", pub)
	}
	// The assembled contract must be one a publish can write into the project.
	bad := strings.Replace(fanoutGraph("outline", "ygg.spec/v1", "", screenBody), "output: ygg.ui/v1", "output: ygg.spec/v1", 1)
	if _, err := ParseGraph("graph.yaml", []byte(publishAfter(bad))); err == nil || !strings.Contains(err.Error(), "ygg.ui/v1") {
		t.Errorf("a publish of a fanout assembling ygg.spec/v1: ParseGraph() = %v, want an error naming ygg.ui/v1", err)
	}
	// A fanout nobody publishes is still fine with any contract, and a publish of a fanout before it is refused.
	early := "name: fan\nversion: 1.0.0\nschema: 2\nnodes:\n  - { id: ui-docs, kind: publish, from: design, to: docs }\n"
	if _, err := ParseGraph("graph.yaml", []byte(early+strings.SplitN(fanoutGraph("outline", "ygg.ui/v1", "", screenBody), "nodes:\n", 2)[1])); err == nil {
		t.Errorf("a publish before its fanout: ParseGraph() = nil, want an error")
	}
}

// A graph may switch the rendered check off for a realm with no pinned browser (change ui-design-quality): a fanout
// that assembles ygg.ui/v1 says render: skip. Odin then draws no prototype; the static rules still hold.
func TestAFanoutMaySkipTheRenderedCheck(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", "\n    render: skip", screenBody)))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if n := g.Nodes[2]; RenderSkip != "skip" || n.Render != RenderSkip {
		t.Errorf("Render = %q, want %q", n.Render, "skip")
	}
	if g, err = ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.ui/v1", "", screenBody))); err != nil || g.Nodes[2].Render != "" {
		t.Errorf("a fanout that says nothing is drawn: %v, %+v", err, g)
	}

	// A review judges the pictures of the rendered check, so a fanout that draws none reviews nothing: with a review
	// node in its body it loads only when reviews is 0.
	g, err = ParseGraph("graph.yaml", []byte(reviewedFanout("\n    render: skip\n    reviews: 0", reviewedScreen, reviewBody)))
	if err != nil {
		t.Fatalf("render: skip, a review node and reviews: 0: %v", err)
	}
	if _, reviewed := g.Nodes[2].ReviewNode(); !reviewed || g.Nodes[2].Render != RenderSkip || g.Nodes[2].ReviewRounds != 0 {
		t.Errorf("render: skip, a review node and reviews: 0: the fanout node = %+v", g.Nodes[2])
	}

	// A fanout of another contract loads, and has no prototype to draw: the key is refused on it.
	other := strings.Replace(screenBody, "ygg.ui/v1", "ygg.spec/v1", 1)
	if _, err := ParseGraph("graph.yaml", []byte(fanoutGraph("outline", "ygg.spec/v1", "", other))); err != nil {
		t.Fatalf("a fanout that assembles ygg.spec/v1: %v", err)
	}
	agent := "name: fan\nversion: 1.0.0\nschema: 2\nnodes:\n  - { id: a, kind: agent, scratch: true, role: planner, prompt: p.md, render: skip, output: ygg.spec/v1 }\n"
	const belongs = ": render belongs to a fanout that assembles ygg.ui/v1, whose items hold the prototypes Odin draws; "
	const unseen = "graph.yaml: node design: render: skip draws no picture, and the review node review judges the pictures of the rendered check: set reviews: 0 or drop render: skip"
	refused := []struct{ name, graph, want string }{
		{"a review by default with nothing drawn", reviewedFanout("\n    render: skip", reviewedScreen, reviewBody), unseen},
		{"a review asked for with nothing drawn", reviewedFanout("\n    reviews: 1\n    render: skip", reviewedScreen, reviewBody), unseen},
		{"a fanout of another contract", fanoutGraph("outline", "ygg.spec/v1", "\n    render: skip", other), "graph.yaml: node design" + belongs + "this one assembles ygg.spec/v1"},
		{"another value", fanoutGraph("outline", "ygg.ui/v1", "\n    render: draw", screenBody), "at '/nodes/2/render': value must be 'skip'"},
		{"a boolean", fanoutGraph("outline", "ygg.ui/v1", "\n    render: false", screenBody), "at '/nodes/2/render': value must be 'skip'"},
		{"an empty value", fanoutGraph("outline", "ygg.ui/v1", "\n    render: \"\"", screenBody), "at '/nodes/2/render': value must be 'skip'"},
		{"an agent node", agent, "graph.yaml: node a" + belongs + "its kind is agent"},
		{"the body node of a fanout", fanoutGraph("outline", "ygg.ui/v1", "", strings.Replace(screenBody, "scratch: true", "scratch: true, render: skip", 1)), "graph.yaml: node screen" + belongs + "its kind is agent"},
		{"the body node of a fanout that skips", fanoutGraph("outline", "ygg.ui/v1", "\n    render: skip", strings.Replace(screenBody, "scratch: true", "scratch: true, render: skip", 1)), "graph.yaml: node screen" + belongs + "its kind is agent"},
		{"an exec node", strings.Replace(fanoutGraph("outline", "ygg.ui/v1", "", screenBody), "repo: . }", "repo: ., render: skip }", 1), "graph.yaml: node build" + belongs + "its kind is exec"},
		{"a node in a foreach", "name: fan\nversion: 1.0.0\nschema: 2\nnodes:\n  - id: each\n    kind: foreach\n    over: tasks\n    nodes:\n      - { id: build, kind: exec, run: [echo], render: skip }\n", "graph.yaml: node build" + belongs + "its kind is exec"},
	}
	for _, c := range refused {
		if _, err := ParseGraph("graph.yaml", []byte(c.graph)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error naming %q", c.name, err, c.want)
		}
	}
}
