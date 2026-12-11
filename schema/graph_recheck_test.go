package schema

import (
	"strings"
	"testing"
)

// recheckGraph is a graph whose merge and pointer nodes are written once at the top and once in a foreach body, each
// with the recheck the test puts in place of %s.
func recheckGraph(top, body string) string {
	return "name: g\nversion: 1.0.0\nschema: 2\nnodes:\n" +
		"  - { id: m, kind: merge, repo: repos/app, checks: [unit]" + top + " }\n" +
		"  - { id: p, kind: pointer, repo: repos/app" + top + " }\n" +
		"  - id: t\n    kind: foreach\n    over: tasks\n    nodes:\n" +
		"      - { id: implement, kind: loop, realm: leaf, role: implementer, output: ygg.implement/v1 }\n" +
		"      - { id: land, kind: merge, realm: leaf" + body + " }\n" +
		"      - { id: move, kind: pointer, realm: leaf" + body + " }\n"
}

func TestAMergeOrAPointerSaysWhetherItRechecksAPassedCommit(t *testing.T) {
	for _, value := range []Recheck{RecheckAlways, RecheckChanged} {
		field := ", recheck: " + string(value)
		g, err := ParseGraph("graph.yaml", []byte(recheckGraph(field, field)))
		if err != nil {
			t.Fatalf("recheck %s: ParseGraph() = %v", value, err)
		}
		body := g.Nodes[2].Body
		for _, n := range []Node{g.Nodes[0], g.Nodes[1], body[1], body[2]} {
			if n.Recheck != value || n.Rechecks() != value {
				t.Errorf("recheck %s: node %s reads %q, Rechecks() %q", value, n.ID, n.Recheck, n.Rechecks())
			}
		}
		part := strings.Replace(recheckGraph(field, field), "schema: 2\n", "schema: 3\nserves: [helheim-go]\n", 1)
		if _, err := ParseGraphPart("graph.yaml", []byte(part)); err != nil {
			t.Errorf("recheck %s: ParseGraphPart() = %v", value, err)
		}
	}
}

func TestANodeWithoutRecheckRechecksAlways(t *testing.T) {
	g, err := ParseGraph("graph.yaml", []byte(recheckGraph("", "")))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	body := g.Nodes[2].Body
	for _, n := range []Node{g.Nodes[0], g.Nodes[1], body[1], body[2]} {
		if n.Rechecks() != RecheckAlways {
			t.Errorf("node %s: Rechecks() = %q, want %q", n.ID, n.Rechecks(), RecheckAlways)
		}
	}
	if (Node{Kind: KindMerge}).Rechecks() != RecheckAlways || RecheckAlways != "always" || RecheckChanged != "changed" {
		t.Errorf("a merge node built in Go rechecks %q; the values are %q and %q", (Node{Kind: KindMerge}).Rechecks(), RecheckAlways, RecheckChanged)
	}
}

func TestParseGraphRefusesABadRecheck(t *testing.T) {
	const bySchema = "jsonschema validation failed"
	head := "name: g\nversion: 1.0.0\nschema: 2\nnodes:\n"
	agent := "  - { id: a, kind: agent, role: planner, prompt: p.md, repo: repos/app"
	foreach := "  - id: t\n    kind: foreach\n    over: tasks\n    nodes:\n      - { id: implement, kind: loop, realm: leaf, role: implementer"
	cases := map[string]string{
		"another value on a merge":       recheckGraph(", recheck: never", ""),
		"another value on a pointer":     strings.Replace(recheckGraph("", ""), "kind: pointer, repo: repos/app", "kind: pointer, repo: repos/app, recheck: sometimes", 1),
		"another value in a body":        recheckGraph("", ", recheck: Always"),
		"an empty value":                 recheckGraph(", recheck: \"\"", ""),
		"recheck on an agent":            head + agent + ", recheck: changed }\n",
		"recheck on an exec":             head + "  - { id: e, kind: exec, run: [echo], recheck: always }\n",
		"recheck on a gate":              head + agent + " }\n  - { id: g, kind: gate, gate: plan, recheck: changed }\n",
		"recheck on a loop of the graph": head + "  - { id: l, kind: loop, repo: repos/app, role: r, prompt: p.md, checks: [unit], recheck: changed }\n",
		"recheck on a loop of a body":    head + foreach + ", recheck: changed }\n",
		"recheck on a foreach":           head + strings.Replace(foreach, "    over: tasks\n", "    over: tasks\n    recheck: changed\n", 1) + " }\n",
	}
	for name, y := range cases {
		if _, err := ParseGraph("graph.yaml", []byte(y)); err == nil || !strings.Contains(err.Error(), bySchema) {
			t.Errorf("%s: ParseGraph() = %v, want an error containing %q", name, err, bySchema)
		}
		part := strings.Replace(y, "schema: 2\n", "schema: 3\nserves: [helheim-go]\n", 1)
		if _, err := ParseGraphPart("graph.yaml", []byte(part)); err == nil {
			t.Errorf("%s: ParseGraphPart() accepted it", name)
		}
	}
}
