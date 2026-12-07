package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const goodView = `{
  "pack": {"name": "demo", "version": "1.0.0", "dir": "/packs/demo", "design_input": true},
  "text": "nodes:\n  - id: a\n",
  "nodes": [
    {"id": "design", "kind": "agent", "line": 2, "end_line": 4, "fields": [{"key": "prompt", "value": "design.md"}]},
    {"id": "build", "kind": "loop", "line": 5, "end_line": 12,
     "fields": [{"key": "output", "value": "ygg.implement/v1"}],
     "implied": [{"key": "attempts", "value": 3}],
     "reviewers": [
       {"id": "build-a", "kind": "reviewer", "line": 7, "end_line": 8, "fields": []},
       {"id": "build-b", "kind": "reviewer", "line": 9, "end_line": 10, "fields": []}
     ]},
    {"id": "each", "kind": "foreach", "line": 13, "end_line": 20, "fields": [],
     "body": [{"id": "inner", "kind": "exec", "line": 15, "end_line": 16, "fields": []}]}
  ],
  "refs": [
    {"from": "build", "to": "design", "kind": "back_to"},
    {"from": "gate", "to": "build", "kind": "reruns", "implied": true},
    {"from": "build", "to": "design", "kind": "reviews"},
    {"from": "tasks", "to": "design", "kind": "from"},
    {"from": "gate", "to": "design", "kind": "deviation_from"},
    {"from": "each", "to": "design", "kind": "over"},
    {"from": "build", "to": "design", "kind": "input"}
  ],
  "verdict": {"contract": {"ok": true}, "machine": {"ok": false, "refusal": "no role"}, "realm": "web"}
}`

func TestGraphViewSchema(t *testing.T) {
	if err := Validate(ContractGraphView, []byte(goodView)); err != nil {
		t.Fatalf("Validate(good view) = %v; want nil", err)
	}
	got, err := Decode[GraphView](ContractGraphView, []byte(goodView))
	if err != nil {
		t.Fatalf("Decode = %v", err)
	}
	if len(got.Nodes) != 3 || len(got.Nodes[1].Reviewers) != 2 || len(got.Nodes[2].Body) != 1 || len(got.Refs) != 7 {
		t.Fatalf("Decode lost structure: %+v", got)
	}
	out, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Decode[GraphView](ContractGraphView, out)
	if err != nil {
		t.Fatalf("Decode of the re-encoded view = %v", err)
	}
	if !reflect.DeepEqual(got, again) {
		t.Errorf("round trip changed the view:\n%+v\n%+v", got, again)
	}

	bad := map[string]string{
		"a ref of kind next":  strings.Replace(goodView, `"kind": "reviews"`, `"kind": "next"`, 1),
		"a node with no line": strings.Replace(goodView, `"id": "design", "kind": "agent", "line": 2,`, `"id": "design", "kind": "agent",`, 1),
		"an unknown key":      strings.Replace(goodView, `"text":`, `"extra": 1, "text":`, 1),
		"an unknown kind":     strings.Replace(goodView, `"kind": "exec"`, `"kind": "shell"`, 1),
	}
	for name, doc := range bad {
		if err := Validate(ContractGraphView, []byte(doc)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
}

func TestGraphStoreSchema(t *testing.T) {
	doc := `{
  "graphs_dir": "/graphs",
  "packs": [{"name": "ok", "version": "1.0.0", "dir": "/graphs/ok"}, {"name": "broken", "error": "pack.yaml: missing"}],
  "roles": [{"name": "builder", "agent": "claude", "model": "opus"}],
  "realms": [{"name": "web", "version": "1.0.0", "checks": ["lint", "test"]}]
}`
	got, err := Decode[GraphStore](ContractGraphStore, []byte(doc))
	if err != nil {
		t.Fatalf("Decode = %v; want nil", err)
	}
	if got.Packs[1].Version != "" || got.Packs[1].Error == "" || got.Realms[0].Checks[1] != "test" {
		t.Errorf("Decode = %+v", got)
	}
	for name, bad := range map[string]string{
		"an unknown key":   `{"graphs_dir": "", "packs": [], "roles": [], "realms": [], "x": 1}`,
		"no realms":        `{"graphs_dir": "", "packs": [], "roles": []}`,
		"a pack with none": `{"graphs_dir": "", "packs": [{"dir": "/x"}], "roles": [], "realms": []}`,
	} {
		if err := Validate(ContractGraphStore, []byte(bad)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
}

func TestGraphVerdictNeedsContract(t *testing.T) {
	v := GraphVerdict{Contract: GraphVerdictPart{OK: false, Refusal: "bad"}, Machine: &GraphVerdictPart{OK: true}}
	if err := v.Check(); err == nil {
		t.Error("Check() = nil; want an error for a machine part after a refused contract")
	}
	for name, ok := range map[string]GraphVerdict{
		"refused alone": {Contract: GraphVerdictPart{Refusal: "bad"}},
		"both pass":     {Contract: GraphVerdictPart{OK: true}, Machine: &GraphVerdictPart{OK: true}},
	} {
		if err := ok.Check(); err != nil {
			t.Errorf("%s: Check() = %v; want nil", name, err)
		}
	}
	doc := strings.Replace(goodView, `"contract": {"ok": true}`, `"contract": {"ok": false, "refusal": "x"}`, 1)
	if _, err := Decode[GraphView](ContractGraphView, []byte(doc)); err == nil {
		t.Error("Decode of a view whose verdict has a machine part after a refusal = nil error")
	}
}
