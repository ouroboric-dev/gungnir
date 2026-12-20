package schema

import (
	"errors"
	"strings"
	"testing"
)

// These four hold the loader's refusals to the text it gave when it named the adapters itself.

func TestLoadFactoryRefusesAnUnknownAgent(t *testing.T) {
	want := "factory.yaml: jsonschema validation failed with 'https://github.com/ouroboric-dev/gungnir/schema/factory.schema.json#'\n" +
		"- at '/roles/planner/agent': value must be one of 'claude-code', 'opencode', 'scripted'"
	_, err := ParseFactory("factory.yaml", []byte("roles:\n  planner: { agent: codex, model: x }\n"+fullCaps), ad)
	if err == nil || err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	// Two roles with an unknown agent: both are named, in role order.
	_, err = ParseFactory("factory.yaml", []byte("roles:\n  b: { agent: codex, model: x }\n  a: { agent: gone, model: x }\n"+fullCaps), ad)
	for _, p := range []string{"/roles/a/agent", "/roles/b/agent"} {
		if err == nil || !strings.Contains(err.Error(), "- at '"+p+"': value must be one of 'claude-code', 'opencode', 'scripted'") {
			t.Errorf("error = %v, want a line for %s", err, p)
		}
	}
	if err != nil && strings.Index(err.Error(), "/roles/a/") > strings.Index(err.Error(), "/roles/b/") {
		t.Errorf("error = %v, want the roles in order", err)
	}
}

func TestLoadFactoryRefusesAnEmptyAgentAsUnknown(t *testing.T) {
	want := "factory.yaml: jsonschema validation failed with 'https://github.com/ouroboric-dev/gungnir/schema/factory.schema.json#'\n" +
		"- at '/roles/planner/agent': value must be one of 'claude-code', 'opencode', 'scripted'"
	_, err := ParseFactory("factory.yaml", []byte("roles:\n  planner: { agent: \"\", model: x }\n"+fullCaps), ad)
	if err == nil || err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestLoadFactoryRefusesAPaidAgentWithoutAUsdCap(t *testing.T) {
	_, err := ParseFactory("factory.yaml", []byte("roles:\n  r: { agent: opencode, model: openrouter/x }\n"+fullCaps+sandboxBlock), ad)
	var ce *CapsError
	if !errors.As(err, &ce) || !ce.Paid || len(ce.Missing) != 2 || ce.Missing[0] != "budget.per_run.usd (role r runs on opencode, which bills a paid API)" {
		t.Errorf("error = %v, want a *CapsError that asks for usd", err)
	}
}

func TestLoadFactoryRefusesALocalModelOnAnAdapterThatCannotRunIt(t *testing.T) {
	_, err := ParseFactory("factory.yaml", []byte("roles:\n  planner: { agent: claude-code, model: local/x }\n"+fullCaps+sandboxBlock), ad)
	want := "factory.yaml: role planner: model local/x is local, and only opencode roles run local models, not claude-code"
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestLoadFactoryRefusesAnAdapterOutsideASandbox(t *testing.T) {
	_, err := ParseFactory("factory.yaml", []byte("roles:\n  r: { agent: claude-code, model: m }\n"+fullCaps), ad)
	want := "factory.yaml: role r runs on claude-code, which runs only in a sandbox; add a sandbox section (spec §6)"
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}
