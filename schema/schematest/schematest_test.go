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
		name          string
		known, sandbx bool
	}{
		{"claude-code", true, true},
		{"opencode", true, true},
		{"scripted", true, false},
		{"codex", false, true},
	} {
		if a.Known(c.name) != c.known || a.SandboxOnly(c.name) != c.sandbx {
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

func TestStandInPiTakesNoOptions(t *testing.T) {
	a := Adapters{}
	if err := a.CheckOptions(schema.Role{Agent: "pi"}); err != nil {
		t.Errorf("pi with none: %v", err)
	}
	if err := a.CheckOptions(schema.Role{Agent: "pi", Options: map[string]any{"x": 1}}); err == nil {
		t.Error("pi with options: nil error")
	}
}
