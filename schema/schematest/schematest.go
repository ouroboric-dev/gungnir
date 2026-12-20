// Package schematest holds a stand-in for the agent registry, for tests of code that loads a factory.yaml.
package schematest

import (
	"slices"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Adapters is the capability table of the design: claude-code and opencode run only in a sandbox, only opencode
// bills a paid API and runs local models, and scripted runs anywhere. An adapter it does not know is paid.
type Adapters struct{}

var _ schema.Adapters = Adapters{}

// Names lists the adapters in the registry's order.
func (Adapters) Names() []string { return []string{"claude-code", "opencode", "scripted"} }

// Known reports whether name is one of Names.
func (a Adapters) Known(name string) bool { return slices.Contains(a.Names(), name) }

// Paid is true for opencode and for an adapter that is not known.
func (Adapters) Paid(r schema.Role) bool { return r.Agent != "claude-code" && r.Agent != "scripted" }

// RunsLocal is true for opencode only.
func (Adapters) RunsLocal(name string) bool { return name == "opencode" }

// SandboxOnly is false for scripted only.
func (Adapters) SandboxOnly(name string) bool { return name != "scripted" }
