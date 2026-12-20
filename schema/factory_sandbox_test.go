package schema

import (
	"strings"
	"testing"
)

const realRoles = `
roles:
  implementer: { agent: claude-code, model: sonnet }
`

const sandboxBlock = `
sandbox:
  engine: unix:///mnt/wsl/podman-sockets/podman-machine-default/podman-user.sock
  mounts:
    - { host: /home/ana/ygg, engine: /mnt/wsl/ygg-bind }
`

func TestFactorySandboxSection(t *testing.T) {
	f, err := ParseFactory("factory.yaml", []byte(realRoles+fullCaps+sandboxBlock+"skills:\n  private_dir: /home/ana/skills\n"), ad)
	if err != nil {
		t.Fatal(err)
	}
	if f.Sandbox == nil || f.Sandbox.Engine != "unix:///mnt/wsl/podman-sockets/podman-machine-default/podman-user.sock" ||
		len(f.Sandbox.Mounts) != 1 || f.Sandbox.Mounts[0].Engine != "/mnt/wsl/ygg-bind" || f.Skills.PrivateDir != "/home/ana/skills" {
		t.Errorf("the sandbox and skills sections were not read: %+v %+v", f.Sandbox, f.Skills)
	}
	// Scripted roles need no sandbox.
	if f, err := ParseFactory("factory.yaml", []byte(scriptedRoles+fullCaps), ad); err != nil || f.Sandbox != nil {
		t.Errorf("a scripted-only config: %v, sandbox %v", err, f.Sandbox)
	}
}

func TestFactorySandboxRefusals(t *testing.T) {
	cases := map[string]struct{ yaml, want string }{
		"a real agent without a sandbox": {realRoles + fullCaps, "role implementer runs on claude-code, which runs only in a sandbox"},
		"an engine that is not a socket": {realRoles + fullCaps + "sandbox:\n  engine: tcp://10.0.0.1:2375\n", "engine"},
		"a relative mount":               {realRoles + fullCaps + "sandbox:\n  engine: unix:///run/p.sock\n  mounts: [ { host: ygg, engine: /mnt/wsl/b } ]\n", "absolute"},
		"the root as a mount":            {realRoles + fullCaps + "sandbox:\n  engine: unix:///run/p.sock\n  mounts: [ { host: /, engine: /mnt/wsl/b } ]\n", "root"},
		"a host listed twice":            {realRoles + fullCaps + "sandbox:\n  engine: unix:///run/p.sock\n  mounts: [ { host: /a, engine: /x }, { host: /a, engine: /y } ]\n", "twice"},
		"an unknown sandbox key":         {realRoles + fullCaps + "sandbox:\n  engine: unix:///run/p.sock\n  privileged: true\n", "privileged"},
		"a relative skills dir":          {scriptedRoles + fullCaps + "skills:\n  private_dir: skills\n", "private_dir"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFactory("factory.yaml", []byte(c.yaml), ad)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("ParseFactory() = %v, want an error naming %q", err, c.want)
			}
		})
	}
}

func TestRolePrice(t *testing.T) {
	roles := "roles:\n  reviewer: { agent: opencode, model: openrouter/x/y, price: { input: 0.14, output: 0.28, cache_read: 0.014 } }\n"
	caps := "budget:\n  per_run: { tokens: 1, turns: 1, usd: 1 }\n  per_day: { tokens: 1, turns: 1, usd: 1 }\n"
	f, err := ParseFactory("factory.yaml", []byte(roles+caps+sandboxBlock), ad)
	if err != nil || f.Roles["reviewer"].Price == nil || f.Roles["reviewer"].Price.Output != 0.28 {
		t.Fatalf("ParseFactory() = %+v, %v", f, err)
	}
	for name, p := range map[string]string{
		"a negative price": "{ input: -1, output: 1 }",
		"no output price":  "{ input: 1 }",
		"an unknown price": "{ input: 1, output: 1, discount: 2 }",
	} {
		bad := "roles:\n  reviewer: { agent: opencode, model: openrouter/x/y, price: " + p + " }\n"
		if _, err := ParseFactory("factory.yaml", []byte(bad+caps+sandboxBlock), ad); err == nil {
			t.Errorf("%s: ParseFactory() = nil, want an error", name)
		}
	}
}

// YAML reads .nan, .inf and -.inf as floats. The YAML-to-JSON step refuses them before the schema runs, so the error
// must name the field, not blame a key.
func TestRolePriceMustBeFinite(t *testing.T) {
	caps := "budget:\n  per_run: { tokens: 1, turns: 1, usd: 1 }\n  per_day: { tokens: 1, turns: 1, usd: 1 }\n"
	for _, bad := range []string{".nan", ".inf", "-.inf"} {
		for name, price := range map[string]string{
			"price.input":       "{ input: " + bad + ", output: 1 }",
			"price.output":      "{ input: 1, output: " + bad + " }",
			"price.cache_read":  "{ input: 1, output: 1, cache_read: " + bad + " }",
			"price.cache_write": "{ input: 1, output: 1, cache_write: " + bad + " }",
		} {
			roles := "roles:\n  reviewer: { agent: opencode, model: openrouter/x/y, price: " + price + " }\n"
			_, err := ParseFactory("factory.yaml", []byte(roles+caps+sandboxBlock), ad)
			if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "key") {
				t.Errorf("%s = %s: ParseFactory() error = %v, want a refusal naming %s", name, bad, err, name)
			}
		}
	}
}

// A role's price may be 0, as the schema allows: a free model. The Go check on role prices is not the local models' one.
func TestRolePriceMayBeZero(t *testing.T) {
	roles := "roles:\n  reviewer: { agent: opencode, model: openrouter/x/y, price: { input: 0, output: 0, cache_read: 0 } }\n"
	caps := "budget:\n  per_run: { tokens: 1, turns: 1, usd: 1 }\n  per_day: { tokens: 1, turns: 1, usd: 1 }\n"
	if _, err := ParseFactory("factory.yaml", []byte(roles+caps+sandboxBlock), ad); err != nil {
		t.Errorf("ParseFactory() error = %v, want none", err)
	}
}

func TestRoleReasoning(t *testing.T) {
	caps := "budget:\n  per_run: { tokens: 1, turns: 1, usd: 1 }\n  per_day: { tokens: 1, turns: 1, usd: 1 }\n"
	load := func(setting string) (*Factory, error) {
		roles := "roles:\n  reviewer: { agent: opencode, model: openrouter/x/y" + setting + " }\n"
		return ParseFactory("factory.yaml", []byte(roles+caps+sandboxBlock), ad)
	}
	for _, v := range []string{"low", "medium", "high", "off"} {
		f, err := load(", reasoning: " + v)
		if err != nil || f.Roles["reviewer"].Reasoning != v {
			t.Errorf("reasoning %s: ParseFactory() = %+v, %v", v, f, err)
		}
	}
	f, err := load("")
	if err != nil || f.Roles["reviewer"].Reasoning != "" {
		t.Errorf("unset: ParseFactory() = %+v, %v, want an empty Reasoning", f, err)
	}
	// Every agent type accepts the setting, as it accepts price.
	for _, role := range []string{"{ agent: claude-code, model: m, reasoning: low }", "{ agent: scripted, model: m, options: { script: s.sh }, reasoning: off }"} {
		if _, err := ParseFactory("factory.yaml", []byte("roles:\n  r: "+role+"\n"+caps+sandboxBlock), ad); err != nil {
			t.Errorf("%s: ParseFactory() = %v", role, err)
		}
	}
	for name, v := range map[string]string{"max": "max", "an empty string": `""`, "a number": "3", "a boolean": "true", "a wrong case": "High"} {
		_, err := load(", reasoning: " + v)
		if err == nil || !strings.Contains(err.Error(), "reasoning") {
			t.Errorf("%s: ParseFactory() = %v, want an error naming reasoning", name, err)
		}
	}
	_, err = load(", reasoning: max")
	for _, want := range []string{"low", "medium", "high", "off"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error for max = %v, want it to list %q", err, want)
		}
	}
}

func TestRoleInactivity(t *testing.T) {
	caps := "budget:\n  per_run: { tokens: 1, turns: 1, usd: 1 }\n  per_day: { tokens: 1, turns: 1, usd: 1 }\n"
	load := func(setting string) (*Factory, error) {
		roles := "roles:\n  reviewer: { agent: opencode, model: openrouter/x/y" + setting + " }\n"
		return ParseFactory("factory.yaml", []byte(roles+caps+sandboxBlock), ad)
	}
	for _, v := range []string{"30s", "5m", "10m", "1h"} {
		f, err := load(", inactivity: " + v)
		if err != nil || f.Roles["reviewer"].Inactivity != v {
			t.Errorf("inactivity %s: ParseFactory() = %+v, %v", v, f, err)
		}
	}
	f, err := load("")
	if err != nil || f.Roles["reviewer"].Inactivity != "" {
		t.Errorf("unset: ParseFactory() = %+v, %v, want an empty Inactivity", f, err)
	}
	for name, v := range map[string]string{"29s": "29s", "1h1s": "1h1s", "a non-duration": "soon"} {
		_, err := load(", inactivity: " + v)
		if err == nil || !strings.Contains(err.Error(), "roles.reviewer.inactivity must be a duration between 30s and 1h") {
			t.Errorf("%s: ParseFactory() = %v, want an error naming roles.reviewer.inactivity", name, err)
		}
	}
	// The schema refuses the rest before the Go check, and still names the field.
	for name, v := range map[string]string{"a bare number": "300", "an empty string": `""`} {
		_, err := load(", inactivity: " + v)
		if err == nil || !strings.Contains(err.Error(), "inactivity") {
			t.Errorf("%s: ParseFactory() = %v, want an error naming inactivity", name, err)
		}
	}
}
