// Package schematest holds a stand-in for the agent registry, for tests of code that loads a factory.yaml.
package schematest

import (
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Adapters is the capability table of the design: claude-code, opencode and pi run only in a sandbox, opencode and pi
// bill a paid API and run local models, and scripted runs anywhere. An adapter it does not know is paid.
type Adapters struct{}

var _ schema.Adapters = Adapters{}

// Names lists the adapters in the registry's order.
func (Adapters) Names() []string { return []string{"claude-code", "opencode", "pi", "scripted"} }

// Known reports whether name is one of Names.
func (a Adapters) Known(name string) bool { return slices.Contains(a.Names(), name) }

// Paid is true for opencode, pi and for an adapter that is not known.
func (Adapters) Paid(r schema.Role) bool { return r.Agent != "claude-code" && r.Agent != "scripted" }

// RunsLocal is true for opencode and pi.
func (Adapters) RunsLocal(name string) bool { return name == "opencode" || name == "pi" }

// SandboxOnly is false for scripted only.
func (Adapters) SandboxOnly(name string) bool { return name != "scripted" }

// optionsName is absolute: the schema library reads a relative name as a URL from the current folder, whose name may not be one.
const optionsName = "https://github.com/ouroboric-dev/gungnir/schema/schematest/scripted-options.schema.json"

// scriptedOptions is the options schema of the scripted adapter: a script, and nothing else.
var scriptedOptions = func() *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(`{"type": "object", "properties": {"script": {"type": "string", "minLength": 1}}, "required": ["script"], "additionalProperties": false}`))
	if err != nil {
		panic(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(optionsName, doc); err != nil {
		panic(err)
	}
	return c.MustCompile(optionsName)
}()

// CheckOptions holds a scripted role's options to its schema; the other adapters take none.
func (Adapters) CheckOptions(r schema.Role) error {
	if r.Agent == "scripted" {
		return schema.ValidateOptions(r, scriptedOptions)
	}
	return schema.ValidateOptions(r, nil)
}
