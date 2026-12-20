package agent

import (
	"slices"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

func localList() *schema.ModelList {
	return &schema.ModelList{
		Server: schema.ModelServerConfig{Name: "llama", Network: "ygg-models", Port: 8080},
		Models: map[string]schema.LocalModelConfig{
			"qwen": {File: "q.gguf", Context: 32768, Output: 4096, Price: schema.Price{Input: 0.1, Output: 0.2}},
		},
	}
}

func testRegistry() Registry {
	return Registry{
		{Name: "alpha", Hosts: func(schema.Role) []string { return []string{"api.example.com"} }, RunsLocal: true, SandboxOnly: true, Paid: func(schema.Role) bool { return true }},
		{Name: "beta"},
	}
}

func TestHostsOfALocalModelIsEmpty(t *testing.T) {
	r := testRegistry()
	if h := Hosts(r, schema.Role{Agent: "alpha", Model: "local/qwen"}); h != nil {
		t.Errorf("a local model's hosts = %v, want none", h)
	}
	if h := Hosts(r, schema.Role{Agent: "alpha", Model: "vendor/x"}); !slices.Equal(h, []string{"api.example.com"}) {
		t.Errorf("hosts = %v, want the spec's", h)
	}
	if h := Hosts(r, schema.Role{Agent: "beta", Model: "x"}); h != nil {
		t.Errorf("a spec with no Hosts gives %v, want none", h)
	}
	if h := Hosts(r, schema.Role{Agent: "nope", Model: "x"}); h != nil {
		t.Errorf("an unknown agent gives %v, want none", h)
	}
}

func TestResolveLocalGivesWhatFillLocalGives(t *testing.T) {
	got, err := ResolveLocal(schema.Role{Agent: "opencode", Model: "local/qwen"}, localList())
	if err != nil {
		t.Fatal(err)
	}
	want := Local{BaseURL: "http://llama:8080/v1", Context: 32768, Output: 4096, Price: schema.Price{Input: 0.1, Output: 0.2}}
	if got != want {
		t.Errorf("ResolveLocal() = %+v, want %+v", got, want)
	}
	own := schema.Price{Input: 3, Output: 4}
	got, err = ResolveLocal(schema.Role{Agent: "opencode", Model: "local/qwen", Price: &own}, localList())
	if err != nil || got.Price != own {
		t.Errorf("a role's own price: ResolveLocal() = %+v, %v, want price %+v", got, err, own)
	}
	for _, c := range []struct {
		name string
		role schema.Role
		list *schema.ModelList
		want string
	}{
		{"no list", schema.Role{Model: "local/qwen"}, nil, "model local/qwen needs the model list, and factory.yaml names none (models: file:)"},
		{"not in the list", schema.Role{Model: "local/other"}, localList(), "model local/other isn't in the model list"},
	} {
		if _, err := ResolveLocal(c.role, c.list); err == nil || err.Error() != c.want {
			t.Errorf("%s: error = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestFindUnknown(t *testing.T) {
	r := testRegistry()
	if s, ok := r.Find("beta"); !ok || s.Name != "beta" {
		t.Errorf("Find(beta) = %+v, %v", s, ok)
	}
	if s, ok := r.Find("codex"); ok || s.Name != "" {
		t.Errorf("Find(codex) = %+v, %v, want the zero Spec and false", s, ok)
	}
}

func TestRegistryAnswersTheSchema(t *testing.T) {
	r := testRegistry()
	if !r.Known("alpha") || r.Known("codex") || !slices.Equal(r.Names(), []string{"alpha", "beta"}) {
		t.Error("Known or Names is wrong")
	}
	if !r.RunsLocal("alpha") || r.RunsLocal("beta") || r.RunsLocal("codex") {
		t.Error("RunsLocal is wrong")
	}
	if !r.SandboxOnly("alpha") || r.SandboxOnly("beta") {
		t.Error("SandboxOnly is wrong")
	}
	// A spec with no Paid func is free; an adapter the registry doesn't know needs a spend limit.
	if !r.Paid(schema.Role{Agent: "alpha"}) || r.Paid(schema.Role{Agent: "beta"}) || !r.Paid(schema.Role{Agent: "codex"}) {
		t.Error("Paid is wrong")
	}
}
