// Package agent is the registry of agent adapters: what each one is and what it can do. The adapters
// themselves live in gleipnir; this package holds only their description, so the schema and the engine ask
// one list and name none.
package agent

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ouroboric-dev/gungnir"
	"github.com/ouroboric-dev/gungnir/schema"
)

// Spec describes one adapter.
type Spec struct {
	Name string
	// API is the protocol that the adapter speaks, schema.APIOpenAI or schema.APIAnthropic: only an endpoint of that
	// protocol can serve it. "" is for an adapter that asks no model, so it needs no place.
	API string
	// Program is the program that a session runs, by the name that the gateway's lists have for it; "" for none.
	Program string
	// New makes the adapter for one step. Make calls it, and nothing else does: New may rely on what Make checks. It starts nothing, so the engine calls it for every step before anything
	// starts: its error refuses the run, such as one for a place that the adapter cannot use.
	New func(s Settings, p Place, env Env) (gungnir.Agent, error)
	// ReadsImages says whether a session at the place reads pictures, before the adapter is made; nil means never.
	ReadsImages func(p Place) bool
	SandboxOnly bool               // false only for scripted
	Options     *jsonschema.Schema // the shape of options:; nil means the adapter takes none
	// Remarks are what a person should know of the place before a run, each one line for the table of steps, such as
	// that no maker shows in the model's name; nil for none.
	Remarks func(p Place) []string
	// Doctor gives warnings on this machine for ygg doctor, each as "<what>: <message>"; nil for none.
	Doctor func(env Env) []string
}

// NeedsPlace reports whether a session of the adapter is served at an endpoint. Each that does reaches it through a
// gateway (gungnir.Task.Gateway), so no adapter names a host.
func (s Spec) NeedsPlace() bool { return s.API != "" }

// Make makes the adapter for one step. Every value that a place leaves out would be the lenient one, so Make refuses a
// place that is not whole before it calls New.
func (s Spec) Make(set Settings, p Place, env Env) (gungnir.Agent, error) {
	if err := s.checkPlace(p); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name, err)
	}
	return s.New(set, p, env)
}

func (s Spec) checkPlace(p Place) error {
	if !s.NeedsPlace() {
		switch {
		case s.Program != "":
			return fmt.Errorf("runs the program %s and names no protocol, so no endpoint could serve it", s.Program)
		case !reflect.ValueOf(p).IsZero():
			return errors.New("asks no model, so it takes no place")
		}
		return nil
	}
	switch {
	case KindOf(p.Kind) != p.Kind:
		return fmt.Errorf("the kind of the endpoint is %q, which is none of %s, %s and %s", p.Kind, schema.EndpointClaude, schema.EndpointOpenRouter, OwnEndpoint)
	case p.Model == "":
		return errors.New("the place names no model")
	case p.Effort == "" && len(p.Efforts) > 0:
		return fmt.Errorf("the model takes the efforts %s, and none is chosen", strings.Join(p.Efforts, ", "))
	case p.Effort != "" && !slices.Contains(p.Efforts, p.Effort):
		return fmt.Errorf("the effort %q is not one that the model takes there", p.Effort)
	}
	return nil
}

// Settings are what the operator's config says of the adapter itself.
type Settings struct {
	Inactivity string         // a duration, the endpoint's or else the role's; "" means the adapter's own
	Options    map[string]any // the role's options:, held to Spec.Options
}

// Place is where one step is served, with the facts of its model there (schema.EndpointModel). It holds neither a
// price nor whether the endpoint is paid, since the money is the engine's, and no name or address of the endpoint.
type Place struct {
	Kind    string   // schema.EndpointClaude, schema.EndpointOpenRouter or OwnEndpoint (KindOf)
	Model   string   // the endpoint's own name for the model; gungnir.Task.Model holds the same
	Context int      // tokens; 0 at claude, whose program knows its models
	Output  int      // the longest answer, in tokens; 0 at claude
	Images  bool     // the model reads pictures there; false at claude, so ask Spec.ReadsImages
	Efforts []string // the words of effort that the model takes there; none when nobody listed them
	Effort  string   // the word to send (schema.EndpointModel.Effort): "off" is sent as none, and "" sends nothing
}

// OwnEndpoint is the kind of every endpoint that ygg does not know.
const OwnEndpoint = "own"

// KindOf returns the kind of the endpoint called name in the config.
func KindOf(name string) string {
	if _, known := schema.KnownEndpoint(name); known {
		return name
	}
	return OwnEndpoint
}

// Env is what the engine gives an adapter when it makes one.
type Env struct {
	Privacy   string // factory.yaml's privacy: "", "standard" or "strict"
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
