package process

import (
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ouroboric-dev/gungnir/schema"
)

// tree is a library's files, by path.
type tree map[string]string

// with returns a copy of the tree with the files of more added or replaced; an empty text removes the file.
func (t tree) with(more tree) tree {
	out := tree{}
	for p, s := range t {
		out[p] = s
	}
	for p, s := range more {
		if s == "" {
			delete(out, p)
			continue
		}
		out[p] = s
	}
	return out
}

func (t tree) fs() fstest.MapFS {
	m := fstest.MapFS{}
	for p, s := range t {
		m[p] = &fstest.MapFile{Data: []byte(s), Mode: 0o644}
	}
	return m
}

// commitOf is a library's commit in the tests: 40 hex, the SHA-1 of its name.
func commitOf(name string) string { return fmt.Sprintf("%x", sha1.Sum([]byte(name))) }

func equal(a, b any) bool { return reflect.DeepEqual(a, b) }

// libraries makes the request's libraries from trees, by name, each at its commit.
func libraries(trees map[string]tree) map[string]Library {
	out := map[string]Library{}
	for name, t := range trees {
		out[name] = Library{Name: name, FS: t.fs(), Commit: commitOf(name)}
	}
	return out
}

func request(graph string, trees map[string]tree) Request {
	return Request{Graph: graph, Libraries: libraries(trees)}
}

// mustResolve resolves the request and checks what holds for every resolution: Flat is FlatYAML parsed back, and
// CheckPrompts passes on Files written to a folder.
func mustResolve(t *testing.T, req Request) *Resolved {
	t.Helper()
	res, err := Resolve(req)
	if err != nil {
		t.Fatalf("Resolve(%s) = %v", req.Graph, err)
	}
	checkFlat(t, res)
	return res
}

func checkFlat(t *testing.T, res *Resolved) {
	t.Helper()
	back, err := schema.ParseRunGraph("graph.yaml", res.FlatYAML)
	if err != nil {
		t.Fatalf("FlatYAML does not parse back: %v\n%s", err, res.FlatYAML)
	}
	if res.Flat == nil {
		t.Fatalf("Flat is nil")
	}
	if !sameGraph(back, res.Flat) {
		t.Errorf("Flat is not FlatYAML parsed back:\n got %+v\nwant %+v", res.Flat.Nodes, back.Nodes)
	}
	dir := t.TempDir()
	for p, b := range res.Files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := back.CheckPrompts(dir); err != nil {
		t.Errorf("CheckPrompts on Files: %v", err)
	}
}

// sameGraph compares two graphs field for field, apart from the file name ParseGraph keeps.
func sameGraph(a, b *schema.Graph) bool {
	return a.Name == b.Name && a.Version == b.Version && a.Schema == b.Schema && equal(a.Nodes, b.Nodes)
}

// wantErr checks that err is a refusal whose text holds every part of want.
func wantErr(t *testing.T, what string, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: want a refusal holding %q, got none", what, want)
		return
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%s: the refusal %q does not hold %q", what, err, w)
		}
	}
}

// jormungandr is a library of steps and loops: a planner, a reuse reviewer, two loop reviewers, a step that works
// in a repo, and the implement loop.
var jormungandr = tree{
	"library.yaml": "name: jormungandr\nlevels: [steps, loops]\n",
	"steps/plan/step.yaml": `name: plan
version: 1.4.0
role: planner
prompt: prompt.md
scratch: true
input: [spec, design, decisions, rejection, date]
output: ygg.plan/v1
skills: [ponytail-review]
timeout: 30m
params:
  turns: { kind: count, default: 25, min: 1, max: 50, sets: max_turns }
`,
	"steps/plan/prompt.md": "Plan the work from the `spec` and the `design`, on the `date`.\n",
	"steps/reuse-review/step.yaml": `name: reuse-review
version: 1.0.0
role: reviewer
prompt: prompts/review.md
scratch: true
input: [plan, spec, rejection]
output: ygg.reuse-review/v1
max_turns: 15
timeout: 10m
`,
	"steps/reuse-review/prompts/review.md": "Review the `plan` for reuse.\n",
	"steps/notes/step.yaml": `name: notes
version: 2.0.0
role: writer
prompt: prompt.md
input: [plan]
output: ygg.design/v1
max_turns: 5
max_tokens: 9000
`,
	"steps/notes/prompt.md": "Write notes on the `plan`.\n",
	"steps/spec-compliance/step.yaml": `name: spec-compliance
version: 1.0.0
role: reviewer
prompt: prompt.md
input: [task, change, open_findings]
output: ygg.review/v1
max_turns: 20
timeout: 10m
`,
	"steps/spec-compliance/prompt.md": "Review the `change` against the `task`.\n",
	"steps/quality/step.yaml": `name: quality
version: 1.1.0
role: reviewer
prompt: prompt.md
input: [task, change]
output: ygg.review/v1
skills: [ponytail-review]
timeout: 10m
params:
  turns: { kind: count, default: 12, min: 1, max: 40, sets: max_turns }
`,
	"steps/quality/prompt.md": "Judge the quality of the `change`.\n",
	"loops/implement/loop.yaml": `name: implement
version: 1.0.0
implementer: leaf
role: implementer
input: [task, open_findings, check_results, rejection, refusal]
output: ygg.implement/v1
max_turns: 60
timeout: 30m
reviewers:
  - { id: spec, step: jormungandr/spec-compliance }
  - { id: quality, step: jormungandr/quality }
params:
  attempts: { kind: count, default: 4, min: 1, max: 10, sets: attempts }
`,
}

// graphHead is the head of a graph part in the voluspa library, before its nodes.
const graphHead = "version: 1.2.0\nschema: 3\nserves: [midgard-react]\n"

// docNodes are inline nodes that write the design and the spec, which the uses bind.
const docNodes = `  - { id: design, kind: agent, role: planner, prompt: prompts/design.md, scratch: true, input: [brief, decisions, rejection, date], output: ygg.design/v1 }
  - { id: design-gate, kind: gate, gate: design }
  - { id: spec, kind: agent, role: planner, prompt: prompts/spec.md, scratch: true, input: [design, decisions, brief, rejection, date], output: ygg.spec/v1 }
`

// voluspa is a library of graphs holding one graph, named name, of the nodes, with the prompts of docNodes.
func voluspa(name, nodes string) tree {
	return tree{
		"library.yaml":                          "name: voluspa\nlevels: [graphs]\n",
		"graphs/" + name + "/graph.yaml":        "name: " + name + "\n" + graphHead + "nodes:\n" + nodes,
		"graphs/" + name + "/prompts/design.md": "Design from the `brief`.\n",
		"graphs/" + name + "/prompts/spec.md":   "Specify the `design`.\n",
	}
}

// software is a graph of inline nodes, a step use and a loop use in a foreach body.
const software = docNodes + `  - id: plan
    step: jormungandr/plan
  - { id: ready, kind: tasks, from: plan, leaves: docs/leaves.yaml }
  - { id: plan-gate, kind: gate, gate: plan, reruns: plan }
  - id: tasks
    kind: foreach
    over: tasks
    nodes:
      - id: implement
        loop: jormungandr/implement
      - { id: land, kind: merge, realm: leaf, back_to: implement }
`
