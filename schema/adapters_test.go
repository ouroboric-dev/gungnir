package schema

import "slices"

// testAdapters is the table of the capability table (spec §4.1) for this package's own tests. It cannot be
// schematest.Adapters: that package imports schema, and a test in package schema may not import it back.
type testAdapters struct{}

var ad Adapters = testAdapters{}

func (testAdapters) Names() []string         { return []string{"claude-code", "opencode", "scripted"} }
func (a testAdapters) Known(n string) bool   { return slices.Contains(a.Names(), n) }
func (testAdapters) RunsLocal(n string) bool { return n == "opencode" }
func (testAdapters) SandboxOnly(n string) bool {
	return n != "scripted"
}

// Paid is true for opencode and for an adapter the stub doesn't know.
func (testAdapters) Paid(r Role) bool { return r.Agent != "claude-code" && r.Agent != "scripted" }
