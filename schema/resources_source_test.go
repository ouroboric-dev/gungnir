package schema

import (
	"slices"
	"strings"
	"testing"
)

func TestResourcesIsASourceForEveryAgentLoopAndReviewer(t *testing.T) {
	nodes := "  - { id: plan, kind: agent, role: planner, prompt: p.md, repo: repos/app, input: [resources], output: ygg.plan/v1 }\n" +
		"  - { id: implement, kind: loop, repo: repos/app, role: implementer, prompt: i.md, checks: [vet], input: [resources], output: ygg.implement/v1, reviewers: [{ id: r, role: reviewer, prompt: r.md, input: [resources], output: ygg.review/v1 }] }\n" +
		"  - id: tasks\n    kind: foreach\n    over: tasks\n    nodes:\n" +
		"      - { id: inner, kind: agent, role: reviewer, prompt: q.md, read_only: true, input: [resources], output: ygg.review/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(nodes)); err != nil {
		t.Errorf("ParseGraph() = %v", err)
	}
}

func TestANodeMayNotBeNamedResources(t *testing.T) {
	nodes := "  - { id: resources, kind: agent, role: planner, prompt: p.md, scratch: true, output: ygg.plan/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(nodes)); err == nil || !strings.Contains(err.Error(), "node resources: the id is a built-in source's name") {
		t.Errorf("ParseGraph() = %v", err)
	}
}

func TestResourcesStandsJustBeforeProject(t *testing.T) {
	got := BuiltinSources()
	want := []string{"scenarios", "scenario_steps", "resources", "project"}
	if len(got) != 20 || !slices.Equal(got[len(got)-4:], want) {
		t.Errorf("BuiltinSources() = %v", got)
	}
}

func TestAboutSaysWhatResourcesHolds(t *testing.T) {
	want := "The files that the operator gives the run, such as page briefs, reference documents and the company's rules, as reference data."
	if got := AboutSource("resources"); got != want {
		t.Errorf("AboutSource(resources) = %q", got)
	}
}
