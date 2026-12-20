package schema

// Adapters is what the schema needs to know about the agent adapters. The schema asks and never names one:
// the registry of the agent package answers in a run, and schematest.Adapters in a test.
type Adapters interface {
	// Known reports whether name is an adapter.
	Known(name string) bool
	// Names lists the adapters in the order the registry holds them.
	Names() []string
	// Paid reports whether the role bills a paid API. An adapter that is not known is paid.
	Paid(role Role) bool
	// RunsLocal reports whether the adapter may name a local/<name> model.
	RunsLocal(name string) bool
	// SandboxOnly reports whether the adapter runs only in a sandbox.
	SandboxOnly(name string) bool
}
