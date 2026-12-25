// Package agent is the registry of agent adapters: what each one is and what it can do. The adapters
// themselves live in gleipnir; this package holds only their description, so the schema and the engine ask
// one list and name none.
package agent

import (
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ouroboric-dev/gungnir"
	"github.com/ouroboric-dev/gungnir/schema"
)

// Spec describes one adapter.
type Spec struct {
	Name        string
	New         func(role schema.Role, env Env) (gungnir.Agent, error)
	ReadsImages func(role schema.Role) bool
	Paid        func(role schema.Role) bool              // bills a paid API; nil means it does not
	RunsLocal   bool                                     // may name a local/<name> model
	SandboxOnly bool                                     // false only for scripted
	Hosts       func(role schema.Role) []string          // firewall hosts; not asked for a local model
	Options     *jsonschema.Schema                       // the shape of options:; nil means the adapter takes none
	Doctor      func(role schema.Role, env Env) []string // warnings for ygg doctor; may be nil
	// Gateway says what a role reaches through a gateway, and refuses a model that is not on its lists with the
	// names it knows; nil for an adapter that uses no gateway. Not asked for a local model.
	Gateway func(role schema.Role) (*GatewayNeed, error)
}

// GatewayNeed is what a role reaches through a gateway.
type GatewayNeed struct {
	Provider string   // "anthropic"
	Models   []string // the full names a session of the role may ask for
}

// Env is what the engine gives an adapter when it makes one.
type Env struct {
	Privacy   string // factory.yaml's privacy: "", "standard" or "strict"
	Models    *schema.ModelList
	Getenv    func(string) string
	ConfigDir string
}

// Registry is the list of adapters, in the order the schema names them.
type Registry []Spec

var _ schema.Adapters = Registry(nil)

// Find returns the adapter called name.
func (r Registry) Find(name string) (Spec, bool) {
	for _, s := range r {
		if s.Name == name {
			return s, true
		}
	}
	return Spec{}, false
}

// Known reports whether the registry holds name.
func (r Registry) Known(name string) bool {
	_, ok := r.Find(name)
	return ok
}

// Names lists the adapters in registry order.
func (r Registry) Names() []string {
	names := make([]string, len(r))
	for i, s := range r {
		names[i] = s.Name
	}
	return names
}

// Paid reports whether the role bills a paid API. An adapter the registry does not hold is paid, so it needs a
// spend limit until someone lists it.
func (r Registry) Paid(role schema.Role) bool {
	s, ok := r.Find(role.Agent)
	if !ok {
		return true
	}
	return s.Paid != nil && s.Paid(role)
}

// RunsLocal reports whether the adapter may name a local model.
func (r Registry) RunsLocal(name string) bool {
	s, ok := r.Find(name)
	return ok && s.RunsLocal
}

// SandboxOnly reports whether the adapter runs only in a sandbox. An adapter the registry does not hold does.
func (r Registry) SandboxOnly(name string) bool {
	s, ok := r.Find(name)
	return !ok || s.SandboxOnly
}

// CheckOptions holds the role's options: block to the schema of its adapter's spec. A role on an adapter the
// registry does not hold is none of its business: the unknown-agent check refused it before.
func (r Registry) CheckOptions(role schema.Role) error {
	s, ok := r.Find(role.Agent)
	if !ok {
		return nil
	}
	return schema.ValidateOptions(role, s.Options)
}

// Hosts returns the hosts a sandbox must open for the role's adapter: the model's API. A local model has none,
// as the sandbox reaches the model server over its own network.
func Hosts(r Registry, role schema.Role) []string {
	if _, local := schema.LocalModel(role.Model); local {
		return nil
	}
	if s, ok := r.Find(role.Agent); ok && s.Hosts != nil {
		return s.Hosts(role)
	}
	return nil
}

// Gateway returns what the role's adapter needs a gateway for: nil for a local model, whose sandbox reaches the
// model server over its own network, and for an adapter that uses none.
func (r Registry) Gateway(role schema.Role) (*GatewayNeed, error) {
	if _, local := schema.LocalModel(role.Model); local {
		return nil, nil
	}
	if s, ok := r.Find(role.Agent); ok && s.Gateway != nil {
		return s.Gateway(role)
	}
	return nil, nil
}
