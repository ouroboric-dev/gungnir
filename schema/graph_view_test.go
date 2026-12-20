package schema

import (
	"encoding/json"
	"errors"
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

// storeWords is a small about of a store: one name of each of its four maps.
const storeWords = `{"kinds": {"exec": "Runs a command."}, "fields": {"run": "The command."},` +
	` "sources": {"brief": "The brief."}, "contracts": {"ygg.plan/v1": "The plan."}}`

func TestGraphStoreSchema(t *testing.T) {
	doc := `{
  "graphs_dir": "/graphs",
  "packs": [{"name": "ok", "version": "1.0.0", "dir": "/graphs/ok"}, {"name": "broken", "error": "pack.yaml: missing"}],
  "roles": [{"name": "builder", "agent": "claude", "model": "opus"}],
  "realms": [{"name": "web", "version": "1.0.0", "checks": ["lint", "test"]}],
  "about": ` + storeWords + `
}`
	got, err := Decode[GraphStore](ContractGraphStore, []byte(doc))
	if err != nil {
		t.Fatalf("Decode = %v; want nil", err)
	}
	if got.Packs[1].Version != "" || got.Packs[1].Error == "" || got.Realms[0].Checks[1] != "test" {
		t.Errorf("Decode = %+v", got)
	}
	for name, bad := range map[string]string{
		"an unknown key":   `{"graphs_dir": "", "packs": [], "roles": [], "realms": [], "about": ` + storeWords + `, "x": 1}`,
		"no realms":        `{"graphs_dir": "", "packs": [], "roles": [], "about": ` + storeWords + `}`,
		"a pack with none": `{"graphs_dir": "", "packs": [{"dir": "/x"}], "roles": [], "realms": [], "about": ` + storeWords + `}`,
	} {
		if err := Validate(ContractGraphStore, []byte(bad)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
}

func TestStoreCarriesTheWords(t *testing.T) {
	store := GraphStore{
		GraphsDir: "/graphs",
		Packs:     []GraphStorePack{{Name: "software", Version: "0.1.0", Dir: "/graphs/software"}},
		Roles: []GraphStoreRole{
			{Name: "designer", Agent: "opencode", Model: "openrouter/a-model", Reasoning: "medium", Images: true, Inactivity: "10m"},
			{Name: "planner", Agent: "claude-code", Model: "opus"},
		},
		Realms: []GraphStoreRealm{},
		About:  About(),
	}
	raw, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode[GraphStore](ContractGraphStore, raw)
	if err != nil {
		t.Fatalf("Decode of a store with its words = %v; want nil", err)
	}
	if !reflect.DeepEqual(got, store) {
		t.Errorf("the round trip changed the store:\n%+v\n%+v", store, got)
	}

	// The store's about holds the sentence of every name of the graph contract.
	kinds, keys := graphNames(t)
	for _, kind := range append(kinds, KindReviewer) {
		if s := got.About.Kinds[kind]; s == "" || s != AboutKind(kind) {
			t.Errorf("about.kinds[%q] = %q; want the sentence of AboutKind", kind, s)
		}
	}
	for _, key := range keys {
		if s := got.About.Fields[key]; s == "" || s != AboutField(key) {
			t.Errorf("about.fields[%q] = %q; want the sentence of AboutField", key, s)
		}
	}
	for _, name := range BuiltinSources() {
		if s := got.About.Sources[name]; s == "" || s != AboutSource(name) {
			t.Errorf("about.sources[%q] = %q; want the sentence of AboutSource", name, s)
		}
	}
	for _, c := range Contracts() {
		if _, ok := c.SchemaFile(); !ok {
			continue
		}
		if s := got.About.Contracts[string(c)]; s == "" || s != AboutContract(c) {
			t.Errorf("about.contracts[%q] = %q; want the description of AboutContract", c, s)
		}
	}

	// A role says its reasoning, images and inactivity only where factory.yaml sets them.
	var doc struct {
		Roles []map[string]any `json:"roles"`
		About map[string]any   `json:"about"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"reasoning", "images", "inactivity"} {
		if _, has := doc.Roles[0][key]; !has {
			t.Errorf("the role designer has no %s in the JSON: %v", key, doc.Roles[0])
		}
		if _, has := doc.Roles[1][key]; has {
			t.Errorf("the role planner sets no %s, and the JSON has it: %v", key, doc.Roles[1])
		}
	}
	for _, key := range []string{"kinds", "fields", "sources", "contracts"} {
		if _, has := doc.About[key]; !has {
			t.Errorf("the JSON of about has no %s", key)
		}
	}

	// What the schema accepts and what it refuses.
	role := `{"name": "designer", "agent": "opencode", "model": "m", "reasoning": "medium", "images": true, "inactivity": "10m"}`
	with := func(roles, about string) string {
		return `{"graphs_dir": "", "packs": [], "roles": [` + roles + `], "realms": []` + about + `}`
	}
	if err := Validate(ContractGraphStore, []byte(with(role, `, "about": `+storeWords))); err != nil {
		t.Errorf("Validate of a store with about and a role's three new fields = %v; want nil", err)
	}
	if err := Validate(ContractGraphStore, []byte(with("", `, "about": `+storeWords))); err != nil {
		t.Errorf("Validate of a store with about and no role = %v; want nil", err)
	}
	err = Validate(ContractGraphStore, []byte(with(role, "")))
	if err == nil || !strings.Contains(err.Error(), "about") {
		t.Errorf("Validate of a store with no about = %v; want an error that names about", err)
	}
	words := `, "about": ` + storeWords
	// Each store is refused, and at the place it is wrong: at is the start of the one error.
	for name, bad := range map[string]struct{ doc, at string }{
		"an unknown key in a role":   {with(strings.Replace(role, `"images"`, `"effort": "high", "images"`, 1), words), "/roles/0 "},
		"images that is no boolean":  {with(strings.Replace(role, `"images": true`, `"images": "yes"`, 1), words), "/roles/0/images "},
		"a reasoning that is a list": {with(strings.Replace(role, `"reasoning": "medium"`, `"reasoning": ["medium"]`, 1), words), "/roles/0/reasoning "},
		"an inactivity in seconds":   {with(strings.Replace(role, `"inactivity": "10m"`, `"inactivity": 600`, 1), words), "/roles/0/inactivity "},
		"an unknown key in about":    {with(role, strings.Replace(words, `"kinds":`, `"gates": {}, "kinds":`, 1)), "/about "},
		"an about with no kinds":     {with(role, strings.Replace(words, `"kinds": {"exec": "Runs a command."}, `, ``, 1)), "/about "},
		"an about with no fields":    {with(role, strings.Replace(words, `"fields": {"run": "The command."},`, ``, 1)), "/about "},
		"an about with no sources":   {with(role, strings.Replace(words, ` "sources": {"brief": "The brief."},`, ``, 1)), "/about "},
		"an about with no contracts": {with(role, strings.Replace(words, `, "contracts": {"ygg.plan/v1": "The plan."}`, ``, 1)), "/about "},
		"a sentence that is no text": {with(role, strings.Replace(words, `"Runs a command."`, `{"text": "Runs a command."}`, 1)), "/about/kinds/exec "},
		"an empty sentence":          {with(role, strings.Replace(words, `"The brief."`, `""`, 1)), "/about/sources/brief "},
		"an about that is a list":    {with(role, `, "about": []`), "/about "},
		"an about that is null":      {with(role, `, "about": null`), "/about "},
		"an unknown key of a store":  {with(role, words+`, "words": {}`), "(document) "},
	} {
		if !json.Valid([]byte(bad.doc)) || bad.doc == with(role, words) {
			t.Fatalf("%s: the fixture is not JSON, or is the good store unchanged: %s", name, bad.doc)
		}
		err := Validate(ContractGraphStore, []byte(bad.doc))
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%s: Validate = %v; want a validation error", name, err)
			continue
		}
		if len(ve.Errors) != 1 || !strings.HasPrefix(ve.Errors[0], bad.at) {
			t.Errorf("%s: Validate = %v; want one error, at %s", name, ve.Errors, bad.at)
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

func TestStoreRoleCarriesItsOptions(t *testing.T) {
	store := GraphStore{
		Roles: []GraphStoreRole{
			{Name: "designer", Agent: "scripted", Model: "none", Options: map[string]any{"script": "toy.yaml"}},
			{Name: "planner", Agent: "claude-code", Model: "opus"},
		},
		Packs:  []GraphStorePack{},
		Realms: []GraphStoreRealm{},
		About:  About(),
	}
	raw, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode[GraphStore](ContractGraphStore, raw)
	if err != nil {
		t.Fatalf("Decode of a store with a role's options = %v; want nil", err)
	}
	if !reflect.DeepEqual(got, store) {
		t.Errorf("the round trip changed the store:\n%+v\n%+v", store, got)
	}
	if strings.Contains(string(raw), `"planner","agent":"claude-code","model":"opus","options"`) {
		t.Error("a role with no options writes an options key")
	}
	bad := strings.Replace(string(raw), `{"script":"toy.yaml"}`, `"toy.yaml"`, 1)
	if err := Validate(ContractGraphStore, []byte(bad)); err == nil {
		t.Error("options as a string validated")
	}
}
