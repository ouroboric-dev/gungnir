package schema

import (
	"strings"
	"testing"
)

// noEmptyAgent fails the test when the loader asks the adapters for an agent with no name.
type noEmptyAgent struct {
	testAdapters
	t *testing.T
}

func (a noEmptyAgent) named(name string) {
	a.t.Helper()
	if name == "" {
		a.t.Error("the adapters are asked for an agent with no name")
	}
}

func (a noEmptyAgent) Known(name string) bool {
	a.named(name)
	return a.testAdapters.Known(name)
}

func (a noEmptyAgent) SandboxOnly(name string) bool {
	a.named(name)
	return a.testAdapters.SandboxOnly(name)
}

func (a noEmptyAgent) CheckOptions(r Role) error {
	a.named(r.Agent)
	return a.testAdapters.CheckOptions(r)
}

// A graph can choose everything, so roles may be left out, be empty, or hold limits alone.
func TestARoleMayHoldLimitsAlone(t *testing.T) {
	for name, c := range map[string]struct {
		roles string
		want  map[string]Role
	}{
		"no roles":      {"", nil},
		"empty roles":   {"roles: {}\n", nil},
		"limits alone":  {"roles: {reviewer: {inactivity: 10m}}\n", map[string]Role{"reviewer": {Inactivity: "10m"}}},
		"an empty role": {"roles: {reviewer: {}}\n", map[string]Role{"reviewer": {}}},
		"beside a role that is whole": {"roles: {planner: {agent: claude-code, model: opus, reasoning: high}, reviewer: {inactivity: 10m}}\n" + sandboxBlock,
			map[string]Role{"planner": {Agent: "claude-code", Model: "opus", Reasoning: "high"}, "reviewer": {Inactivity: "10m"}}},
	} {
		// Most have no sandbox: a role with no agent is none that needs one.
		f, err := ParseFactory("factory.yaml", []byte(c.roles+fullCaps), noEmptyAgent{t: t})
		if err != nil {
			t.Errorf("%s: ParseFactory() = %v", name, err)
			continue
		}
		if len(f.Roles) != len(c.want) {
			t.Errorf("%s: Roles = %+v, want %+v", name, f.Roles, c.want)
		}
		for role, want := range c.want {
			got := f.Roles[role]
			if got.Agent != want.Agent || got.Model != want.Model || got.Reasoning != want.Reasoning || got.Inactivity != want.Inactivity {
				t.Errorf("%s: the role %s = %+v, want %+v", name, role, got, want)
			}
		}
	}
}

// The schema and the Go check refuse the same entries, and the operator reads the message of the check.
func TestARoleHoldsAnAgentAndAModelTogether(t *testing.T) {
	for name, c := range map[string]struct{ role, want string }{
		"an agent alone":            {"{agent: opencode}", "roles.reviewer: agent without model"},
		"a model alone":             {"{model: opus, inactivity: 10m}", "roles.reviewer: model without agent"},
		"an empty model":            {`{agent: opencode, model: ""}`, "roles.reviewer: agent without model"},
		"an empty agent":            {`{agent: "", model: opus}`, "roles.reviewer: model without agent"},
		"an effort alone":           {"{reasoning: high}", "roles.reviewer: reasoning without agent and model"},
		"an effort and limits":      {"{reasoning: off, inactivity: 10m}", "roles.reviewer: reasoning without agent and model"},
		"an effort with an agent":   {"{agent: opencode, reasoning: high}", "roles.reviewer: agent without model"},
		"options with no agent":     {"{options: {script: x.yaml}}", "roles.reviewer: options without agent and model"},
		"options and limits, alone": {"{options: {}, inactivity: 10m}", "roles.reviewer: options without agent and model"},
	} {
		text := []byte("roles: {reviewer: " + c.role + "}\n" + fullCaps + sandboxBlock)
		doc, err := decodeYAML("factory.yaml", text)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate("factory.yaml", "factory.schema.json", doc); err == nil {
			t.Errorf("%s: the schema takes it", name)
		}
		_, err = ParseFactory("factory.yaml", text, ad)
		refusal(t, name, err, "factory.yaml: ", c.want)
		if err != nil && strings.Contains(err.Error(), "jsonschema") {
			t.Errorf("%s: the refusal is the schema's: %v", name, err)
		}
	}
}
