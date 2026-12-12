package schema

import (
	"strings"
	"testing"
)

const (
	proposalNode = "  - { id: proposal, kind: agent, role: planner, prompt: p.md, scratch: true, output: ygg.proposal/v1 }\n"
	deltaNode    = "  - { id: delta, kind: agent, role: planner, prompt: d.md, scratch: true, input: [proposal], output: ygg.delta/v1 }\n"
	planNode     = "  - { id: plan, kind: agent, role: planner, prompt: l.md, scratch: true, input: [proposal], output: ygg.plan/v1 }\n"
	designNode   = "  - { id: design, kind: agent, role: planner, prompt: g.md, scratch: true, output: ygg.design/v1 }\n"
)

func publish(id, from, extra string) string {
	return "  - { id: " + id + ", kind: publish, from: " + from + ", to: docs" + extra + " }\n"
}

func TestTheSourceProjectIsAScratchAgentsOnly(t *testing.T) {
	ok := "  - { id: reader, kind: agent, role: planner, prompt: r.md, scratch: true, input: [project], output: ygg.design/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(ok)); err != nil {
		t.Errorf("a scratch agent with project: ParseGraph() = %v", err)
	}
	cases := map[string]struct{ nodes, want string }{
		"a non-scratch agent": {
			"  - { id: reader, kind: agent, role: planner, prompt: r.md, repo: repos/app, input: [project], output: ygg.design/v1 }\n",
			"node reader: input project is a source only for a scratch agent"},
		"a loop": {
			"  - id: implement\n    kind: loop\n    repo: repos/app\n    role: implementer\n    prompt: i.md\n    checks: [vet]\n    input: [project]\n    output: ygg.implement/v1\n",
			"node implement: input project is a source only for a scratch agent"},
		"a reviewer": {
			"  - id: implement\n    kind: loop\n    repo: repos/app\n    role: implementer\n    prompt: i.md\n    checks: [vet]\n    output: ygg.implement/v1\n" +
				"    reviewers:\n      - { id: spec, role: reviewer, prompt: r.md, input: [project], output: ygg.review/v1 }\n",
			"node implement: reviewer spec: input project is a source only for a scratch agent"},
		"a node named project": {
			"  - { id: project, kind: agent, role: planner, prompt: r.md, scratch: true, output: ygg.design/v1 }\n",
			"node project: the id is a built-in source's name"},
	}
	for name, c := range cases {
		_, err := ParseGraph("graph.yaml", typed(c.nodes))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error containing %q", name, err, c.want)
		}
	}
	if got := BuiltinSources(); got[len(got)-1] != SourceProject || SourceProject != "project" {
		t.Errorf("BuiltinSources() ends with %q, want project last", got[len(got)-1])
	}
}

func TestThePublishLayout(t *testing.T) {
	passes := map[string]string{
		"a proposal": proposalNode + publish("pub", "proposal", ", layout: change"),
		"a delta":    proposalNode + deltaNode + publish("pub", "delta", ", layout: change"),
		"a plan":     proposalNode + planNode + publish("pub", "plan", ", layout: change"),
		"docs":       designNode + publish("pub", "design", ", layout: docs"),
		"no layout":  designNode + publish("pub", "design", ""),
	}
	for name, nodes := range passes {
		g, err := ParseGraph("graph.yaml", typed(nodes))
		if err != nil {
			t.Errorf("%s: ParseGraph() = %v", name, err)
			continue
		}
		if name == "a proposal" && g.Nodes[1].Layout != LayoutChange {
			t.Errorf("Layout = %q, want %q", g.Nodes[1].Layout, LayoutChange)
		}
	}
	refused := map[string]struct{ nodes, want string }{
		"no proposal node": {"  - { id: plan, kind: agent, role: planner, prompt: l.md, scratch: true, output: ygg.plan/v1 }\n" +
			publish("pub", "plan", ", layout: change"), "node pub: layout: change needs exactly one node in the graph whose output is ygg.proposal/v1; there is none"},
		"two proposal nodes before": {proposalNode + strings.Replace(proposalNode, "id: proposal", "id: proposal2", 1) +
			publish("pub", "proposal", ", layout: change"), "node pub: layout: change needs exactly one node in the graph whose output is ygg.proposal/v1; there are 2"},
		"a second proposal after the publish": {proposalNode + publish("pub", "proposal", ", layout: change") +
			strings.Replace(proposalNode, "id: proposal", "id: proposal2", 1),
			"node pub: layout: change needs exactly one node in the graph whose output is ygg.proposal/v1; there are 2"},
		"a second proposal in a body": {proposalNode + publish("pub", "proposal", ", layout: change") +
			"  - id: each\n    kind: fanout\n    over: proposal\n    assemble: ygg.ui/v1\n    nodes:\n" +
			"      - { id: inner, kind: agent, role: planner, prompt: p.md, scratch: true, output: ygg.proposal/v1 }\n",
			"node pub: layout: change needs exactly one node in the graph whose output is ygg.proposal/v1; there are 2"},
		"the proposal after the publish": {"  - { id: plan, kind: agent, role: planner, prompt: l.md, scratch: true, output: ygg.plan/v1 }\n" +
			publish("pub", "plan", ", layout: change") + proposalNode,
			"node pub: layout: change needs the node whose output is ygg.proposal/v1 before it; it comes after"},
		"a design": {proposalNode + designNode + publish("pub", "design", ", layout: change"),
			"node pub: layout: change publishes ygg.proposal/v1, ygg.delta/v1 or ygg.plan/v1, not ygg.design/v1"},
		"an unknown layout": {designNode + publish("pub", "design", ", layout: elsewhere"), "layout"},
		"layout on an agent": {"  - { id: design, kind: agent, role: planner, prompt: g.md, scratch: true, layout: change, output: ygg.design/v1 }\n",
			"layout"},
	}
	for name, c := range refused {
		_, err := ParseGraph("graph.yaml", typed(c.nodes))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error containing %q", name, err, c.want)
		}
	}
}
