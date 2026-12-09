package schema

import (
	"strings"
	"testing"
)

const namedNodes = "" +
	"  - { id: ui--spec, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [brief], output: ygg.spec/v1 }\n" +
	"  - id: ui--build\n    kind: loop\n    repo: app\n    role: coder\n    prompt: prompts/build.md\n    checks: [test]\n    output: ygg.implement/v1\n    input: [ui--spec]\n    input_names: { ui--spec: spec }\n" +
	"    reviewers:\n      - { id: r, role: reviewer, prompt: prompts/r.md, input: [ui--spec, change], input_names: { ui--spec: spec }, output: ygg.review/v1 }\n"

func TestAnInputNameIsWhatThePromptCallsTheInput(t *testing.T) {
	g, err := ParseGraph("graph.yaml", typed(namedNodes))
	if err != nil {
		t.Fatal(err)
	}
	loop := g.Nodes[1]
	if got := loop.InputName("ui--spec"); got != "spec" {
		t.Errorf("Node.InputName(ui--spec) = %q, want spec", got)
	}
	if got := loop.InputName("brief"); got != "brief" {
		t.Errorf("Node.InputName(brief) = %q, want brief", got)
	}
	r := loop.Reviewers[0]
	if got := r.InputName("ui--spec"); got != "spec" {
		t.Errorf("Reviewer.InputName(ui--spec) = %q, want spec", got)
	}
	if got := r.InputName("change"); got != "change" {
		t.Errorf("Reviewer.InputName(change) = %q, want change", got)
	}

	// A node's reviews counts as one of its inputs, and the key is allowed in a foreach body.
	ok := "" +
		"  - { id: a--spec, kind: agent, role: planner, prompt: s.md, scratch: true, output: ygg.spec/v1 }\n" +
		"  - { id: conformance, kind: agent, role: reviewer, prompt: c.md, scratch: true, reviews: a--spec, input_names: { a--spec: spec }, output: ygg.conformance/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(ok)); err != nil {
		t.Errorf("input_names on a reviews id: %v", err)
	}

	cases := map[string]struct{ nodes, want string }{
		"a key that is no input": {
			"  - { id: spec, kind: agent, role: planner, prompt: s.md, scratch: true, input: [brief], input_names: { design: d }, output: ygg.spec/v1 }\n",
			"node spec: input_names key design is not an entry of its input"},
		"a reviewer key that is no input": {
			strings.Replace(namedNodes, "input: [ui--spec, change], input_names: { ui--spec: spec }", "input: [change], input_names: { ui--spec: spec }", 1),
			"node ui--build, reviewer r: input_names key ui--spec is not an entry of its input"},
		"a value that is no id": {
			strings.Replace(namedNodes, "input_names: { ui--spec: spec }\n    reviewers", "input_names: { ui--spec: Spec }\n    reviewers", 1),
			"input_names"},
		"a key that is no id": {
			strings.Replace(namedNodes, "input_names: { ui--spec: spec }\n    reviewers", "input_names: { Ui: spec }\n    reviewers", 1),
			"input_names"},
		"a node that takes no input": {
			"  - { id: run, kind: exec, run: [true], input_names: { a: b } }\n",
			"input_names"},
	}
	for name, c := range cases {
		_, err := ParseGraph("graph.yaml", typed(c.nodes))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error holding %q", name, err, c.want)
		}
	}
	body := "" +
		"  - { id: plan, kind: agent, role: planner, prompt: p.md, scratch: true, input: [brief], output: ygg.plan/v1 }\n" +
		"  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }\n" +
		"  - id: each\n    kind: foreach\n    over: tasks\n    nodes:\n" +
		"      - { id: work, kind: agent, role: coder, prompt: w.md, input: [task, plan], input_names: { plan: the-plan }, output: ygg.implement/v1 }\n"
	if _, err := ParseGraph("graph.yaml", typed(body)); err != nil {
		t.Errorf("input_names in a body: %v", err)
	}
}

func TestCheckPromptsReadsInputNames(t *testing.T) {
	g, err := ParseGraph("graph.yaml", typed(namedNodes))
	if err != nil {
		t.Fatal(err)
	}
	dir := packWith(t, map[string]string{
		"prompts/spec.md":  "Work from the `brief`.",
		"prompts/build.md": "Build what the `spec` says.",
		"prompts/r.md":     "Review the `change` against the `spec`.",
	})
	if err := g.CheckPrompts(dir); err != nil {
		t.Errorf("CheckPrompts() with the short names = %v", err)
	}
	// The graph's own id is not what the prompt may call it.
	dir = packWith(t, map[string]string{
		"prompts/spec.md":  "Work from the `brief`.",
		"prompts/build.md": "Build what the `ui--spec` says.",
		"prompts/r.md":     "`change` `spec`",
	})
	err = g.CheckPrompts(dir)
	want := "graph.yaml: node ui--build: prompts/build.md names the input `ui--spec`, which the session does not declare"
	if err == nil || err.Error() != want {
		t.Errorf("CheckPrompts() with the id = %v, want %q", err, want)
	}
	// A name the session does not declare is still refused, though another session renames it.
	dir = packWith(t, map[string]string{
		"prompts/spec.md":  "Work from the `brief` and the `spec`.",
		"prompts/build.md": "`spec`",
		"prompts/r.md":     "`change` `spec`",
	})
	err = g.CheckPrompts(dir)
	want = "graph.yaml: node ui--spec: prompts/spec.md names the input `spec`, which the session does not declare"
	if err == nil || err.Error() != want {
		t.Errorf("CheckPrompts() with an undeclared name = %v, want %q", err, want)
	}
}
