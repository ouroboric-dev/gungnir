package schema

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// legacyNodes decodes the nodes of a graph file as schema 2 reads them, before ParseGraph's checks and defaults.
func legacyNodes(t *testing.T, data []byte) []Node {
	t.Helper()
	var g struct {
		Nodes []Node `yaml:"nodes"`
	}
	if err := yaml.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return g.Nodes
}

// inlineAll converts every node of a part to the schema-2 node it writes; it fails on a use.
func inlineAll(t *testing.T, nodes []PartNode) []Node {
	t.Helper()
	out := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		m, ok := n.inline()
		if !ok {
			t.Fatalf("node %s is a use, not an inline node", n.ID)
		}
		out = append(out, m)
	}
	return out
}

// partHead is the head of a graph part, before its nodes.
const partHead = "name: test\nversion: 1.0.0\nschema: 3\nserves: [helheim-go]\n"

// everyKind holds an inline node of every kind and place of schema 2 that the copy of Voluspa's graph lacks, each
// with every key schema 2 allows it.
const everyKind = partHead + `nodes:
  - id: setup
    kind: exec
    run: [make, setup]
    repo: api
    timeout: 5m
  - id: write
    kind: agent
    role: implementer
    prompt: prompts/write.md
    read_only: true
    max_turns: 10
    max_tokens: 1000
    skills: [retro]
    repo: api
    timeout: 10m
    input: [brief, outline]
    input_names: {outline: plan}
    output: ygg.design/v1
  - id: build
    kind: loop
    repo: api
    role: implementer
    prompt: prompts/build.md
    skills: [retro]
    max_turns: 5
    max_tokens: 100
    timeout: 1h
    attempts: 2
    input: [brief]
    input_names: {brief: request}
    output: ygg.implement/v1
    checks: [test]
    reviewers:
      - id: style
        role: reviewer
        prompt: prompts/style.md
        skills: [ponytail-review]
        max_turns: 3
        max_tokens: 10
        timeout: 5m
        input: [brief, change]
        input_names: {change: diff}
        output: ygg.review/v1
  - id: land
    kind: merge
    repo: api
    checks: [test]
    timeout: 5m
    back_to: build
    returns: 3
  - id: move
    kind: pointer
    repo: api
    checks: [test]
    acceptance: [accept]
    generated: [REPOS.md]
    timeout: 5m
    back_to: build
    returns: 1
  - id: approve
    kind: gate
    gate: merge
    reruns: build
  - id: per-task
    kind: foreach
    over: tasks
    nodes:
      - id: prepare
        kind: exec
        run: [make]
        timeout: 1m
      - id: note
        kind: agent
        role: planner
        prompt: prompts/note.md
        read_only: true
        max_turns: 2
        max_tokens: 5
        skills: [retro]
        timeout: 1m
        input: [task]
        input_names: {task: work}
        output: ygg.design/v1
      - id: approve-note
        kind: gate
        gate: feature
        reruns: note
      - id: work
        kind: loop
        realm: leaf
        role: implementer
        skills: [retro]
        max_turns: 6
        max_tokens: 50
        timeout: 30m
        attempts: 4
        input: [task, change]
        input_names: {task: job}
        output: ygg.implement/v1
        reviewers:
          - id: check
            role: reviewer
            prompt: prompts/check.md
            input: [task]
            output: ygg.review/v1
      - id: merge-task
        kind: merge
        realm: leaf
        timeout: 5m
        back_to: work
        returns: 2
      - id: move-task
        kind: pointer
        realm: leaf
        acceptance: [accept]
        generated: [REPOS.md]
        timeout: 5m
        back_to: work
        returns: 2
`

func TestAGraphPartAcceptsEveryInlineNodeOfSchemaTwo(t *testing.T) {
	data := part(t, "graph.yaml")
	p, err := ParseGraphPart("graph.yaml", data)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "software" || p.Version != "0.1.0" || p.Schema != GraphPartSchema ||
		!reflect.DeepEqual(p.Serves, []string{"midgard-react", "helheim-go"}) {
		t.Errorf("part = %s %s schema %d serves %v", p.Name, p.Version, p.Schema, p.Serves)
	}
	// The copy is a valid schema-2 graph with its schema put back.
	legacy := strings.Replace(strings.Replace(string(data), "schema: 3\n", "schema: 2\n", 1), "serves: [midgard-react, helheim-go]\n", "", 1)
	if _, err := ParseGraph("graph.yaml", []byte(legacy)); err != nil {
		t.Fatalf("the copy is not a schema-2 graph: %v", err)
	}
	if got, want := inlineAll(t, p.Nodes), legacyNodes(t, data); len(want) != 22 || !reflect.DeepEqual(got, want) {
		t.Errorf("the part's nodes differ from schema 2's:\n got %+v\nwant %+v", got, want)
	}

	// YAML anchors and aliases read as they do in schema 2, across nodes too.
	aliased := partHead + "nodes:\n  - id: a\n    kind: agent\n    role: planner\n    prompt: p.md\n    input: &in [brief]\n    output: ygg.design/v1\n  - id: b\n    kind: agent\n    role: planner\n    prompt: p.md\n    input: *in\n    output: ygg.design/v1\n"
	if r, err := ParseGraphPart("graph.yaml", []byte(aliased)); err != nil || !reflect.DeepEqual(r.Nodes[1].Input, []string{"brief"}) {
		t.Errorf("an alias: %v", err)
	}

	q, err := ParseGraphPart("every.yaml", []byte(everyKind))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := inlineAll(t, q.Nodes), legacyNodes(t, []byte(everyKind)); len(want) != 7 || !reflect.DeepEqual(got, want) {
		t.Errorf("the part's nodes differ from schema 2's:\n got %+v\nwant %+v", got, want)
	}
	if len(q.Nodes) != 7 {
		t.Fatalf("the part holds %d nodes, want 7", len(q.Nodes))
	}
	if body := q.Nodes[6].Body; len(body) != 6 || body[3].RealmFrom != RealmLeaf || body[3].Reviewers[0].ID != "check" {
		t.Errorf("the foreach body = %+v", body)
	}

	// What schema 2 refuses for a kind and a place, a graph part refuses too; and the checks of one node hold.
	agent := "  - id: a\n    kind: agent\n    role: planner\n    prompt: p.md\n    output: ygg.design/v1\n"
	foreach := func(body string) string {
		return "  - id: each\n    kind: foreach\n    over: tasks\n    nodes:\n" + body
	}
	indent := func(s string) string {
		return strings.ReplaceAll(strings.TrimSuffix("    "+s, "\n"), "\n", "\n    ") + "\n"
	}
	// Each refusal below breaks one of these, which a graph part accepts.
	bodyLoop := "      - id: l\n        kind: loop\n        realm: leaf\n        role: r\n        output: ygg.implement/v1\n"
	bodyPointer := "      - id: m\n        kind: pointer\n        realm: leaf\n"
	fanout := agent + "  - id: f\n    kind: fanout\n    over: a\n    assemble: ygg.design/v1\n    nodes:\n" + indent(strings.Replace(agent, "id: a", "id: b", 1)+"    scratch: true\n")
	topLoop := "  - id: l\n    kind: loop\n    repo: api\n    role: r\n    prompt: p.md\n    checks: [test]\n    output: ygg.implement/v1\n"
	for name, nodes := range map[string]string{
		"an agent": agent, "an agent in a body": foreach(indent(agent)), "a loop of a body": foreach(bodyLoop),
		"a pointer of a body": foreach(bodyPointer), "a fanout": fanout, "a loop": topLoop,
		"a merge": "  - id: m\n    kind: merge\n    repo: api\n    checks: [test]\n",
	} {
		if _, err := ParseGraphPart("graph.yaml", []byte(partHead+"nodes:\n"+nodes)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string]struct{ nodes, want string }{
		"run on an agent":                {agent + "    run: [make]\n", ""},
		"an unknown key":                 {agent + "    colour: red\n", ""},
		"nodes on an agent":              {agent + "    nodes: []\n", ""},
		"realm on a loop of the graph":   {strings.Replace(topLoop, "    repo: api\n", "    realm: leaf\n    repo: api\n", 1), ""},
		"repo in a foreach body":         {foreach(indent(agent + "    repo: api\n")), ""},
		"prompt on a loop of a body":     {foreach(bodyLoop + "        prompt: p.md\n"), ""},
		"checks on a pointer of a body":  {foreach(bodyPointer + "        checks: [test]\n"), ""},
		"a foreach in a foreach body":    {foreach(indent(foreach(indent(agent)))), ""},
		"a foreach with no over":         {"  - id: each\n    kind: foreach\n    nodes:\n" + indent(agent), ""},
		"a fanout with no assemble":      {strings.Replace(fanout, "    assemble: ygg.design/v1\n", "", 1), ""},
		"an unknown kind":                {"  - id: x\n    kind: shell\n", ""},
		"a scratch agent with a repo":    {agent + "    scratch: true\n    repo: api\n", "a scratch agent names no repo"},
		"a prompt outside the part":      {strings.Replace(agent, "p.md", "../p.md", 1), "must be a path inside"},
		"an output that is no contract":  {strings.Replace(agent, "ygg.design/v1", "ygg.nothing/v1", 1), "is not a contract"},
		"a loop that returns no change":  {strings.Replace(topLoop, "ygg.implement/v1", "ygg.design/v1", 1), "a loop returns the implementation"},
		"a merge of the project":         {"  - id: m\n    kind: merge\n    repo: .\n    checks: [test]\n", "not the project itself"},
		"render on a fanout of no UI":    {strings.Replace(fanout, "    nodes:\n", "    render: skip\n    nodes:\n", 1), "render belongs to"},
		"an id used twice":               {agent + agent, `"a" is used twice`},
		"a body id used twice":           {agent + foreach(indent(agent)), `"a" is used twice`},
		"a use with an inline node's id": {agent + "  - id: a\n    step: jormungandr/plan\n", `"a" is used twice`},
	} {
		_, err := ParseGraphPart("graph.yaml", []byte(partHead+"nodes:\n"+c.nodes))
		if err == nil {
			t.Errorf("%s: want a refusal", name)
			continue
		}
		if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q lacks %q", name, err, c.want)
		}
		if !strings.Contains(err.Error(), "graph.yaml") {
			t.Errorf("%s: error %q names no file", name, err)
		}
	}
}

func TestAGraphPartDeclaresWhatItServesAndItsBoundary(t *testing.T) {
	head := "name: inc\nversion: 1.0.0\nschema: 3\n"
	node := "nodes:\n  - id: g\n    kind: grade\n"
	p, err := ParseGraphPart("graph.yaml", []byte(head+"serves: [midgard-react]\ndesign_input: true\ninputs: [spec, plan]\noutputs: [g]\n"+node))
	if err != nil {
		t.Fatal(err)
	}
	if !p.DesignInput || !reflect.DeepEqual(p.Inputs, []string{"spec", "plan"}) || !reflect.DeepEqual(p.Outputs, []string{"g"}) {
		t.Errorf("part = %+v", p)
	}
	for name, text := range map[string]string{
		"no serves":           head + node,
		"an empty serves":     head + "serves: []\n" + node,
		"a realm twice":       head + "serves: [midgard-react, midgard-react]\n" + node,
		"a bad realm":         head + "serves: [Midgard]\n" + node,
		"a realm of a dash":   head + "serves: [midgard-]\n" + node,
		"schema 2":            strings.Replace(head, "schema: 3", "schema: 2", 1) + "serves: [midgard-react]\n" + node,
		"no nodes":            head + "serves: [midgard-react]\nnodes: []\n",
		"an input not a name": head + "serves: [midgard-react]\ninputs: [Spec]\n" + node,
		"an input twice":      head + "serves: [midgard-react]\ninputs: [spec, spec]\n" + node,
		"an unknown key":      head + "serves: [midgard-react]\nowner: x\n" + node,
		"no version":          strings.Replace(head, "version: 1.0.0\n", "", 1) + "serves: [midgard-react]\n" + node,
		"two documents":       head + "serves: [midgard-react]\n" + node + "---\nname: x\n",
	} {
		if _, err := ParseGraphPart("graph.yaml", []byte(text)); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}
	_, err = ParseGraphPart("graph.yaml", []byte(head+"serves: [Midgard]\n"+node))
	refuses(t, err, "graph.yaml", "inc", "Midgard", "realm")
}

const uses = partHead + `nodes:
  - id: plan
    step: jormungandr/plan
    with: {turns: 30, role: planner}
    bind: {spec: spec-node}
    reviews: design
    repo: api
  - graph: voluspa/ui-design
  - id: ui
    graph: voluspa/ui-design
    with: {screens: 3}
    bind: {spec: plan}
  - id: build
    loop: jormungandr/implement
    repo: api
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: implement
        loop: jormungandr/implement
        with: {attempts: 3, reviewers: [jormungandr/quality]}
      - id: note
        step: jormungandr/note
`

func TestAUseCannotChangeWhatItsPartFixes(t *testing.T) {
	p, err := ParseGraphPart("graph.yaml", []byte(uses))
	if err != nil {
		t.Fatal(err)
	}
	type use struct {
		lv  Level
		ref Ref
		ok  bool
	}
	at := func(n PartNode) use { lv, ref, ok := n.Use(); return use{lv, ref, ok} }
	if len(p.Nodes) != 5 || len(p.Nodes[4].Body) != 2 {
		t.Fatalf("the part holds %d nodes, want 5 and a body of 2", len(p.Nodes))
	}
	body := p.Nodes[4].Body
	for i, c := range []struct {
		n    PartNode
		want use
	}{
		{p.Nodes[0], use{LevelStep, Ref{"jormungandr", "plan"}, true}},
		{p.Nodes[1], use{LevelGraph, Ref{"voluspa", "ui-design"}, true}},
		{p.Nodes[2], use{LevelGraph, Ref{"voluspa", "ui-design"}, true}},
		{p.Nodes[3], use{LevelLoop, Ref{"jormungandr", "implement"}, true}},
		{p.Nodes[4], use{}},
		{body[0], use{LevelLoop, Ref{"jormungandr", "implement"}, true}},
		{body[1], use{LevelStep, Ref{"jormungandr", "note"}, true}},
	} {
		if got := at(c.n); got != c.want {
			t.Errorf("node %d: Use() = %+v, want %+v", i, got, c.want)
		}
	}
	if n := p.Nodes[0]; n.ID != "plan" || n.With["turns"] != 30 || n.With["role"] != "planner" || n.Bind["spec"] != "spec-node" || n.Reviews != "design" || n.Repo != "api" {
		t.Errorf("step use = %+v", n)
	}
	if n := p.Nodes[1]; n.ID != "" || n.With != nil || n.Bind != nil {
		t.Errorf("graph use with no id = %+v", n)
	}
	if n := body[0]; !reflect.DeepEqual(n.With["reviewers"], []any{"jormungandr/quality"}) || n.With["attempts"] != 3 {
		t.Errorf("loop use = %+v", n)
	}
	if _, ok := p.Nodes[0].inline(); ok {
		t.Error("a use converted to an inline node")
	}
	if _, ok := p.Nodes[4].inline(); ok {
		t.Error("a foreach whose body holds uses converted to an inline node")
	}

	step := "  - id: s\n    step: jormungandr/plan\n"
	loop := "  - id: l\n    loop: jormungandr/implement\n"
	graph := "  - graph: voluspa/ui-design\n"
	for _, key := range []string{"prompt", "gate", "checks", "kind", "role", "input", "output", "attempts", "timeout", "nodes", "reviewers", "scratch", "input_names"} {
		value := map[string]string{"nodes": "[]", "checks": "[test]", "input": "[brief]", "reviewers": "[]", "scratch": "true", "input_names": "{a: b}", "attempts": "2", "timeout": "1m"}[key]
		if value == "" {
			value = "x"
		}
		for name, n := range map[string]string{"step": step, "loop": loop, "graph": graph} {
			_, err := ParseGraphPart("graph.yaml", []byte(partHead+"nodes:\n"+n+"    "+key+": "+value+"\n"))
			refuses(t, err, "graph.yaml", "graph test", "key "+key, "cannot change what its part fixes")
			if t.Failed() {
				t.Fatalf("a %s use with %s", name, key)
			}
		}
	}
	for name, c := range map[string]struct{ nodes, want string }{
		"reviews on a loop use":         {loop + "    reviews: design\n", "key reviews"},
		"reviews on a graph use":        {graph + "    reviews: design\n", "key reviews"},
		"repo on a graph use":           {graph + "    repo: api\n", "key repo"},
		"a step use with no id":         {"  - step: jormungandr/plan\n", "needs an id"},
		"a loop use with no id":         {"  - loop: jormungandr/implement\n", "needs an id"},
		"a use of a step and a loop":    {step + "    loop: jormungandr/implement\n", "names one part"},
		"a use of a step and a graph":   {step + "    graph: voluspa/ui-design\n", "names one part"},
		"a bad reference":               {"  - id: s\n    step: jormungandr/Plan\n", "not a part reference"},
		"a reference with no library":   {"  - id: s\n    step: plan\n", "not a part reference"},
		"repo on a use in a body":       {"  - id: each\n    kind: foreach\n    over: tasks\n    nodes:\n      - id: s\n        step: jormungandr/plan\n        repo: api\n", "foreach body names no repo"},
		"a with key that is not a name": {step + "    with: {Turns: 3}\n", "with"},
		"a bind value that is no id":    {step + "    bind: {spec: Spec}\n", "bind"},
		"a bind key that is no name":    {step + "    bind: {Spec: plan}\n", "bind"},
		"a use whose id is no id":       {"  - id: S\n    step: jormungandr/plan\n", ""},
	} {
		_, err := ParseGraphPart("graph.yaml", []byte(partHead+"nodes:\n"+c.nodes))
		if err == nil {
			t.Errorf("%s: want a refusal", name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "graph.yaml") {
			t.Errorf("%s: error %q lacks %q", name, err, c.want)
		}
	}
}

func TestDoubleDashIsReservedForIncludes(t *testing.T) {
	agent := func(id string) string {
		return "  - id: " + id + "\n    kind: agent\n    role: planner\n    prompt: p.md\n    output: ygg.design/v1\n"
	}
	loop := "  - id: l\n    kind: loop\n    repo: api\n    role: r\n    prompt: p.md\n    output: ygg.implement/v1\n    reviewers:\n      - id: a--b\n        role: r\n        prompt: q.md\n        output: ygg.review/v1\n"
	for name, text := range map[string]string{
		"a part name":         strings.Replace(partHead, "name: test", "name: my--part", 1) + "nodes:\n" + agent("a"),
		"an inline node's id": partHead + "nodes:\n" + agent("a--b"),
		"a body node's id":    partHead + "nodes:\n  - id: each\n    kind: foreach\n    over: tasks\n    nodes:\n      - id: in--body\n        kind: exec\n        run: [make]\n",
		"a fanout body's id":  partHead + "nodes:\n" + agent("a") + "  - id: f\n    kind: fanout\n    over: a\n    assemble: ygg.design/v1\n    nodes:\n      - id: b--c\n        kind: agent\n        role: r\n        prompt: p.md\n        scratch: true\n        output: ygg.design/v1\n",
		"a reviewer's id":     partHead + "nodes:\n" + loop,
		"a step use's id":     partHead + "nodes:\n  - id: x--y\n    step: jormungandr/plan\n",
		"a loop use's id":     partHead + "nodes:\n  - id: x--y\n    loop: jormungandr/implement\n",
		"a graph use's id":    partHead + "nodes:\n  - id: x--y\n    graph: voluspa/ui-design\n",
		"a part reference":    partHead + "nodes:\n  - id: x\n    step: jormungandr/plan--b\n",
		"an input name":       partHead + "inputs: [spec--a]\nnodes:\n" + agent("a"),
		"an output":           partHead + "outputs: [a--b]\nnodes:\n" + agent("a"),
		"a bind name":         partHead + "nodes:\n  - id: x\n    step: jormungandr/plan\n    bind: {spec--a: a}\n",
		"a parameter's path":  partHead + "params:\n  n: {kind: count, default: 3, min: 1, max: 5, sets: x--y.attempts}\nnodes:\n" + agent("a"),
		"a parameter's name":  partHead + "params:\n  n--m: {kind: count, default: 3, min: 1, max: 5, sets: a.max_turns}\nnodes:\n" + agent("a"),
	} {
		_, err := ParseGraphPart("graph.yaml", []byte(text))
		refuses(t, err, "graph.yaml", "--", "reserved for includes")
		if t.Failed() {
			t.Fatalf("%s", name)
		}
	}
	if _, err := ParseGraphPart("graph.yaml", []byte(partHead+"nodes:\n"+agent("a-b"))); err != nil {
		t.Errorf("a single dash is refused: %v", err)
	}
}

func TestAGraphParameterNamesAPathAndAField(t *testing.T) {
	param := func(kind, def, sets string) string {
		bounds := ""
		if kind == "count" {
			bounds = ", min: 1, max: 100"
		}
		return fmt.Sprintf("params:\n  p: {kind: %s, default: %s%s, sets: %s}\nnodes:\n  - id: g\n    kind: grade\n", kind, def, bounds, sets)
	}
	for _, c := range []struct{ kind, def, sets string }{
		{"count", "3", "tasks.implement.attempts"},
		{"count", "3", "build.attempts"},
		{"count", "30", "plan.max_turns"},
		{"tokens", "1000", "plan.max_tokens"},
		{"duration", "30m", "plan.timeout"},
		{"role", "planner", "plan.role"},
		{"count", "2", "land.returns"},
		{"count", "2", "ui-design.parallel"},
		{"count", "2", "ui-design.reviews"},
		{"loop", "jormungandr/implement", "tasks.implement.loop"},
		{"step", "jormungandr/plan", "plan.step"},
		{"graph", "voluspa/ui-design", "ui.graph"},
		{"steps", "[jormungandr/quality]", "tasks.implement.reviewers"},
		{"switch", "true", "tasks.implement.strict"},
		{"count", "3", "ui.inner.deeper.attempts"},
	} {
		p, err := ParseGraphPart("graph.yaml", []byte(partHead+param(c.kind, c.def, c.sets)))
		if err != nil {
			t.Errorf("sets %s (%s): %v", c.sets, c.kind, err)
			continue
		}
		if p.Params["p"].Sets != c.sets || p.Params["p"].Kind != ParamKind(c.kind) {
			t.Errorf("sets %s: params = %+v", c.sets, p.Params)
		}
	}
	for _, c := range []struct{ kind, def, sets, want string }{
		{"count", "3", "attempts", "a path of node ids"},
		{"count", "3", ".attempts", "a path of node ids"},
		{"count", "3", "tasks..attempts", "a path of node ids"},
		{"count", "3", "Tasks.attempts", "a path of node ids"},
		{"count", "3", "tasks.implement.", "a path of node ids"},
		{"count", "3", "tasks.Attempts", "a path of node ids"},
		{"count", "3", "tasks.input_names", "which no parameter may set"},
		{"count", "3", "tasks.implement.gate", "which no parameter may set"},
		{"count", "3", "plan.kind", "which no parameter may set"},
		{"count", "3", "plan.prompt", "which no parameter may set"},
		{"count", "3", "plan.repo", "which no parameter may set"},
		{"count", "3", "land.checks", "which no parameter may set"},
		{"count", "3", "land.back_to", "which no parameter may set"},
		{"count", "3", "plan.read_only", "which no parameter may set"},
		{"count", "3", "ready.parts", "which no parameter may set"},
		{"count", "3", "gate.reruns", "which no parameter may set"},
		{"count", "3", "spec-gate.deviation_from", "which no parameter may set"},
		{"count", "3", "tasks.over", "which no parameter may set"},
		{"count", "3", "tasks.nodes", "which no parameter may set"},
		{"count", "3", "plan.input", "which no parameter may set"},
		{"count", "3", "plan.scratch", "which no parameter may set"},
		{"count", "3", "plan.when", "which no parameter may set"},
		{"count", "3", "ui-design.render", "which no parameter may set"},
		{"count", "3", "ui-design.assemble", "which no parameter may set"},
		{"count", "3", "move.acceptance", "which no parameter may set"},
		{"count", "3", "move.generated", "which no parameter may set"},
		{"count", "3", "land.realm", "which no parameter may set"},
		{"count", "3", "setup.run", "which no parameter may set"},
		{"count", "3", "docs.from", "which no parameter may set"},
		{"count", "3", "docs.to", "which no parameter may set"},
		{"count", "3", "ready.leaves", "which no parameter may set"},
		{"count", "3", "plan.output", "which no parameter may set"},
		{"tokens", "30", "plan.max_turns", "cannot set"},
		{"count", "30", "plan.max_tokens", "cannot set"},
		{"step", "jormungandr/implement", "tasks.implement.loop", "cannot set"},
		{"loop", "jormungandr/plan", "plan.step", "cannot set"},
		{"count", "3", "x--y.attempts", "reserved for includes"},
	} {
		_, err := ParseGraphPart("graph.yaml", []byte(partHead+param(c.kind, c.def, c.sets)))
		refuses(t, err, "graph.yaml", "parameter p of graph test", c.sets, c.want)
	}
	for name, decl := range map[string]string{
		"a count with no bounds":  "{kind: count, default: 3, sets: a.attempts}",
		"a default out of bounds": "{kind: count, default: 30, min: 1, max: 10, sets: a.attempts}",
		"bounds on a role":        "{kind: role, default: planner, min: 1, max: 2, sets: a.role}",
		"a bad role":              "{kind: role, default: Planner, sets: a.role}",
		"a bad reference":         "{kind: loop, default: implement, sets: a.loop}",
		"no default":              "{kind: duration, sets: a.timeout}",
		"no sets":                 "{kind: duration, default: 1m}",
		"an unknown kind":         "{kind: colour, default: red, sets: a.colour}",
		"a bad name":              "{kind: duration, default: 1m, sets: a.timeout}\n  Bad: {kind: duration, default: 1m, sets: a.timeout}",
	} {
		text := partHead + "params:\n  p: " + decl + "\nnodes:\n  - id: g\n    kind: grade\n"
		if _, err := ParseGraphPart("graph.yaml", []byte(text)); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}
}

// TestAGraphPartsContainersAreSchemaTwos guards the one copy graph-part.schema.json holds: its foreach and fanout
// nodes are graph.schema.json's, but for the body, which may hold uses.
func TestAGraphPartsContainersAreSchemaTwos(t *testing.T) {
	read := func(name string) map[string]any {
		raw, err := files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	// norm drops descriptions and the body, and writes graph.schema.json's local refs as the part schema does.
	var norm func(v any) any
	norm = func(v any) any {
		switch v := v.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, e := range v {
				if k == "description" || k == "nodes" {
					continue
				}
				if s, ok := e.(string); ok && k == "$ref" {
					e = strings.TrimPrefix(s, "graph.schema.json")
				}
				out[k] = norm(e)
			}
			return out
		case []any:
			out := make([]any, len(v))
			for i, e := range v {
				out[i] = norm(e)
			}
			return out
		}
		return v
	}
	graph := read("graph.schema.json")["$defs"].(map[string]any)["node"].(map[string]any)
	part := read("graph-part.schema.json")["$defs"].(map[string]any)
	for _, kind := range []string{"foreach", "fanout"} {
		var want map[string]any
		for _, b := range graph["oneOf"].([]any) {
			props := b.(map[string]any)["properties"].(map[string]any)
			if props["kind"].(map[string]any)["const"] == kind {
				want = b.(map[string]any)
			}
		}
		got := norm(part[kind]).(map[string]any)
		w := norm(want).(map[string]any)
		// graph.schema.json requires id and kind on every node, outside the branch; the part's copy says it inside.
		w["type"], w["required"] = "object", append([]any{"id", "kind"}, w["required"].([]any)...)
		if !reflect.DeepEqual(got, w) {
			t.Errorf("%s:\n got %v\nwant %v", kind, got, w)
		}
	}
}

// TestAGraphPartReadsMergeKeysAsSchemaTwo: a YAML merge key (<<) reads as schema 2 reads it (explicit keys win, an
// earlier map of a list wins over a later one, merges nest), and what it merges in goes through the same split and
// checks as a written key: a merged body is the PartNode's.
func TestAGraphPartReadsMergeKeysAsSchemaTwo(t *testing.T) {
	merged := partHead + `nodes:
  - &agent
    id: a
    kind: agent
    role: planner
    prompt: p.md
    output: ygg.design/v1
  - <<: [*agent, {role: reviewer, max_turns: 3}]
    id: b
    prompt: q.md
  - id: each
    <<: {kind: foreach, over: tasks, nodes: [{<<: {<<: {timeout: 5m}, kind: exec, run: [make]}, id: run-it}]}
  - <<: {step: jormungandr/plan, with: {turns: 3}}
    id: s
`
	p, err := ParseGraphPart("graph.yaml", []byte(merged))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Nodes) != 4 || len(p.Nodes[2].Body) != 1 {
		t.Fatalf("nodes = %+v", p.Nodes)
	}
	var embedded func(nodes []PartNode)
	embedded = func(nodes []PartNode) {
		for _, n := range nodes {
			if n.Node.Body != nil {
				t.Errorf("node %s: the embedded Node.Body holds %d nodes", n.ID, len(n.Node.Body))
			}
			embedded(n.Body)
		}
	}
	embedded(p.Nodes)
	if got, want := inlineAll(t, p.Nodes[:3]), legacyNodes(t, []byte(merged))[:3]; !reflect.DeepEqual(got, want) {
		t.Errorf("the merged nodes differ from schema 2's:\n got %+v\nwant %+v", got, want)
	}
	if b := p.Nodes[1]; b.Role != "planner" || b.MaxTurns != 3 || b.Prompt != "q.md" || b.Output != "ygg.design/v1" {
		t.Errorf("node b = %+v", b)
	}
	if lv, ref, ok := p.Nodes[3].Use(); !ok || lv != LevelStep || ref.Part != "plan" || p.Nodes[3].With["turns"] != 3 {
		t.Errorf("the merged use = %+v", p.Nodes[3])
	}

	for name, c := range map[string]struct{ nodes, want string }{
		"a merged body's reserved id": {"  - <<: {kind: foreach, over: tasks, nodes: [{id: p--q, kind: exec, run: [make]}]}\n    id: c\n", "reserved for includes"},
		"a merged body's id twice":    {"  - id: a\n    kind: grade\n  - <<: {kind: foreach, over: tasks, nodes: [{id: a, kind: exec, run: [make]}]}\n    id: c\n", `"a" is used twice`},
		"a merged key on a use":       {"  - <<: {step: jormungandr/plan, prompt: x.md}\n    id: s\n", "the key prompt is not a key of a use"},
		"a merged prompt outside":     {"  - <<: {kind: agent, role: r, prompt: ../p.md, output: ygg.design/v1}\n    id: a\n", "must be a path inside"},
	} {
		_, err := ParseGraphPart("graph.yaml", []byte(partHead+"nodes:\n"+c.nodes))
		refuses(t, err, "graph.yaml", "graph test", c.want)
		if t.Failed() {
			t.Fatalf("%s", name)
		}
	}
}

func TestRolesOfAGraphPart(t *testing.T) {
	const node = "nodes:\n  - { id: look, step: a/look }\n"
	p, err := ParseGraphPart("graph.yaml", []byte(partHead+"roles:\n  reviewer: { agent: pi, model: glm-5, reasoning: low }\n  planner: { agent: claude-code, model: opus }\n"+node))
	if err != nil {
		t.Fatalf("ParseGraphPart() = %v", err)
	}
	want := map[string]Choice{"reviewer": {Agent: "pi", Model: "glm-5", Reasoning: "low"}, "planner": {Agent: "claude-code", Model: "opus"}}
	if !reflect.DeepEqual(p.Roles, want) {
		t.Errorf("Roles = %+v, want %+v", p.Roles, want)
	}
	for roles, want := range map[string][]string{
		"{ r: { agent: pi, model: openrouter/z-ai/glm-5 } }": {"graph.yaml", "graph test", "roles.r.model", "no place"},
		"{ r: { agent: pi } }":                               {"/roles/r", "model"},
		"{ r: { agent: pi, model: m, reasoning: max } }":     {"/roles/r/reasoning"},
		"{ r: { agent: pi, model: m, endpoint: home } }":     {"/roles/r", "endpoint"},
		"{}": {"/roles"},
	} {
		_, err := ParseGraphPart("graph.yaml", []byte(partHead+"roles: "+roles+"\n"+node))
		refusal(t, roles, err, want...)
	}
	_, err = ParseGraphPart("graph.yaml", []byte(partHead+"nodes:\n  - { id: look, step: a/look, choice: { agent: pi, model: m, graph: a/b } }\n"))
	refusal(t, "a choice at a use", err, "look", "choice", "roles")
}
