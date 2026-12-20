package schema

import (
	"strings"
	"testing"
)

const optCaps = "budget:\n  per_run: { tokens: 1000, turns: 10, usd: 1 }\n  per_day: { tokens: 2000, turns: 20, usd: 2 }\n" + sandboxBlock

// anyOptions is an adapter table that takes whatever options a role writes, to show the loader reads none.
type anyOptions struct{ testAdapters }

func (anyOptions) CheckOptions(Role) error { return nil }

func TestOptionsAreOpaqueToTheLoader(t *testing.T) {
	y := "roles:\n  planner:\n    agent: claude-code\n    model: opus\n    options:\n      depth: 3\n      tags: [a, b]\n      nested: { x: 1 }\n" + optCaps
	f, err := ParseFactory("factory.yaml", []byte(y), anyOptions{})
	if err != nil {
		t.Fatalf("ParseFactory() = %v", err)
	}
	o := f.Roles["planner"].Options
	if o["depth"] != 3 || len(o["tags"].([]any)) != 2 || o["nested"].(map[string]any)["x"] != 1 {
		t.Errorf("Options = %#v", o)
	}
	// The JSON schema asks only for an object.
	bad := "roles:\n  planner: { agent: claude-code, model: opus, options: nope }\n" + optCaps
	if _, err := ParseFactory("factory.yaml", []byte(bad), anyOptions{}); err == nil {
		t.Error("options: a string was accepted")
	}
	// The adapter's own table reads a good script block.
	ok := "roles:\n  planner:\n    agent: scripted\n    model: none\n    options: { script: toy.yaml }\n" + optCaps
	f, err = ParseFactory("factory.yaml", []byte(ok), ad)
	if err != nil || f.Roles["planner"].Options["script"] != "toy.yaml" {
		t.Errorf("a script block: %+v, %v", f, err)
	}
}

func TestAnOptionsKeyTheAdapterDoesNotKnowIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ options, want string }{
		"an unknown key": {"{ script: s.yaml, scrpt: x }", `factory.yaml: role designer: options: unknown key "scrpt"`},
		"a missing key":  {"{}", `factory.yaml: role designer: options: missing script`},
		"a wrong type":   {"{ script: 3 }", `factory.yaml: role designer: options: script must be a string`},
		"an empty value": {`{ script: "" }`, `factory.yaml: role designer: options: script`},
	} {
		y := "roles:\n  designer: { agent: scripted, model: none, options: " + c.options + " }\n" + optCaps
		_, err := ParseFactory("factory.yaml", []byte(y), ad)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%s: ParseFactory() = %v, want one line holding %q", name, err, c.want)
		}
	}
	// A role with no options: block at all is a missing script too.
	_, err := ParseFactory("factory.yaml", []byte("roles:\n  designer: { agent: scripted, model: none }\n"+optCaps), ad)
	if err == nil || !strings.Contains(err.Error(), "role designer: options: missing script") {
		t.Errorf("no options: ParseFactory() = %v", err)
	}
}

func TestOptionsOnAnAdapterThatTakesNoneAreRefused(t *testing.T) {
	y := "roles:\n  implementer: { agent: opencode, model: m, options: { script: s.yaml } }\n" + optCaps
	_, err := ParseFactory("factory.yaml", []byte(y), ad)
	if err == nil || !strings.Contains(err.Error(), "factory.yaml: role implementer: opencode takes no options (got \"script\")") {
		t.Errorf("ParseFactory() = %v", err)
	}
	// An empty block is no options.
	y = "roles:\n  implementer: { agent: claude-code, model: m, options: {} }\n" + optCaps
	if _, err := ParseFactory("factory.yaml", []byte(y), ad); err != nil {
		t.Errorf("an empty block: %v", err)
	}
}

func TestScriptIsNoLongerACommonField(t *testing.T) {
	for _, agent := range []string{"scripted", "claude-code"} {
		y := "roles:\n  planner: { agent: " + agent + ", model: none, script: toy.yaml, options: { script: toy.yaml } }\n" + optCaps
		_, err := ParseFactory("factory.yaml", []byte(y), ad)
		if err == nil || !strings.Contains(err.Error(), "additional properties 'script' not allowed") {
			t.Errorf("%s: ParseFactory() = %v, want a refusal of script", agent, err)
		}
	}
}

func TestAnOldScriptRoleIsToldWhereScriptWent(t *testing.T) {
	y := "roles:\n  planner: { agent: scripted, model: none, script: toy.yaml }\n" + optCaps
	_, err := ParseFactory("factory.yaml", []byte(y), ad)
	want := "factory.yaml: role planner: script: is now options: { script: toy.yaml }"
	if err == nil || err.Error() != want {
		t.Errorf("ParseFactory() = %v, want %q", err, want)
	}
}

// priceAdapters pays only for a role that has a price, so Paid must see the whole role.
type priceAdapters struct{ testAdapters }

func (priceAdapters) Paid(r Role) bool { return r.Price != nil }

func TestPaysPerTokenAsksPaidWithTheWholeRole(t *testing.T) {
	f := &Factory{Roles: map[string]Role{"p": {Agent: "opencode", Model: "m", Price: &Price{Input: 1, Output: 1}}}}
	if !f.PaysPerToken(priceAdapters{}) {
		t.Error("PaysPerToken() = false, want true for a role with a price")
	}
}
