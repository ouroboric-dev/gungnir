package schematest

import (
	"slices"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

func TestAdaptersIsTheCapabilityTable(t *testing.T) {
	var a schema.Adapters = Adapters{}
	if !slices.Equal(a.Names(), []string{"claude-code", "opencode", "scripted"}) {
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
