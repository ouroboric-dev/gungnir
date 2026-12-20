package schematest

import (
	"slices"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

func TestAdaptersIsTheCapabilityTable(t *testing.T) {
	var a schema.Adapters = Adapters{}
	if !slices.Equal(a.Names(), []string{"claude-code", "opencode", "pi", "scripted"}) {
		t.Errorf("Names() = %v", a.Names())
	}
	for _, c := range []struct {
		name                       string
		known, paid, local, sandbx bool
	}{
		{"claude-code", true, false, false, true},
		{"opencode", true, true, true, true},
		{"scripted", true, false, false, false},
		{"codex", false, true, false, true},
	} {
		if a.Known(c.name) != c.known || a.Paid(schema.Role{Agent: c.name}) != c.paid || a.RunsLocal(c.name) != c.local || a.SandboxOnly(c.name) != c.sandbx {
			t.Errorf("%s: wrong answers", c.name)
		}
	}
}

func TestAdaptersCheckOptions(t *testing.T) {
	a := Adapters{}
	if err := a.CheckOptions(schema.Role{Agent: "scripted", Options: map[string]any{"script": "s.yaml"}}); err != nil {
		t.Errorf("a script: %v", err)
	}
	if err := a.CheckOptions(schema.Role{Agent: "scripted"}); err == nil {
		t.Error("scripted with no options: nil error")
	}
	if err := a.CheckOptions(schema.Role{Agent: "claude-code"}); err != nil {
		t.Errorf("claude-code with none: %v", err)
	}
	if err := a.CheckOptions(schema.Role{Agent: "opencode", Options: map[string]any{"x": 1}}); err == nil {
		t.Error("opencode with options: nil error")
	}
}

func TestStandInKnowsPi(t *testing.T) {
	a := Adapters{}
	if !slices.Equal(a.Names(), []string{"claude-code", "opencode", "pi", "scripted"}) {
		t.Errorf("Names() = %v", a.Names())
	}
	if !a.Known("pi") || !a.SandboxOnly("pi") {
		t.Error("pi: want known and sandbox-only")
	}
}

func TestStandInPiRunsLocalAndIsPaid(t *testing.T) {
	a := Adapters{}
	if !a.RunsLocal("pi") || !a.Paid(schema.Role{Agent: "pi"}) {
		t.Error("pi: want RunsLocal and Paid")
	}
	if a.Paid(schema.Role{Agent: "claude-code"}) || a.Paid(schema.Role{Agent: "scripted"}) || !a.Paid(schema.Role{Agent: "opencode"}) {
		t.Error("Paid changed for another adapter")
	}
}

func TestStandInPiTakesNoOptions(t *testing.T) {
	a := Adapters{}
	if err := a.CheckOptions(schema.Role{Agent: "pi"}); err != nil {
		t.Errorf("pi with none: %v", err)
	}
	if err := a.CheckOptions(schema.Role{Agent: "pi", Options: map[string]any{"x": 1}}); err == nil {
		t.Error("pi with options: nil error")
	}
}
