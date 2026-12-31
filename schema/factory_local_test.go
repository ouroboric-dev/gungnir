package schema

import (
	"slices"
	"strings"
	"testing"
)

func TestLocalModelReadsTheName(t *testing.T) {
	for model, want := range map[string]string{"local/qwen3.8-27b": "qwen3.8-27b", "local/a": "a", "local/" + strings.Repeat("a", 64): strings.Repeat("a", 64)} {
		if name, ok := LocalModel(model); !ok || name != want {
			t.Errorf("LocalModel(%q) = %q, %v; want %q, true", model, name, ok, want)
		}
	}
	for _, model := range []string{"", "openrouter/x", "local", "local/", "locale/x", "local/x/y"} {
		if _, ok := LocalModel(model); ok {
			t.Errorf("LocalModel(%q) is ok, want false", model)
		}
	}
}

func TestLocalModelsOfAConfig(t *testing.T) {
	f := &Factory{Roles: map[string]Role{"reviewer": {Model: "local/q"}, "checker": {Model: "local/a"}, "other": {Model: "local/q"}, "judge": {Model: "q"}}}
	if got := f.LocalModels(); !slices.Equal(got, []string{"a", "q"}) {
		t.Errorf("LocalModels() = %q, want [a q]", got)
	}
}

func TestLocalModelIsNotPaid(t *testing.T) {
	for _, c := range []struct {
		agent, model string
		want         bool
	}{
		{"opencode", "local/q", false},
		{"opencode", "openrouter/x", true},
		{"opencode", "", true},
		{"claude-code", "opus", false},
		{"scripted", "none", false},
	} {
		if got := PaidModel(ad, c.agent, c.model); got != c.want {
			t.Errorf("PaidModel(%q, %q) = %v, want %v", c.agent, c.model, got, c.want)
		}
	}
	if !ad.Paid(Role{Agent: "opencode"}) || ad.Paid(Role{Agent: "claude-code"}) || ad.Paid(Role{Agent: "scripted"}) {
		t.Error("PaidAPI(agent) must keep its meaning: true for opencode, false for claude-code and scripted")
	}
}
