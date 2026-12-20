package schema

import (
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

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

// scriptedOptions is the options schema of the scripted adapter (spec §3.5), as AA-T09 gives it.
var scriptedOptions = func() *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(`{"type": "object", "properties": {"script": {"type": "string", "minLength": 1}}, "required": ["script"], "additionalProperties": false}`))
	if err != nil {
		panic(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("scripted-options.json", doc); err != nil {
		panic(err)
	}
	return c.MustCompile("scripted-options.json")
}()

// CheckOptions holds only scripted to its schema; the others take none.
func (testAdapters) CheckOptions(r Role) error {
	if r.Agent == "scripted" {
		return ValidateOptions(r, scriptedOptions)
	}
	return ValidateOptions(r, nil)
}
