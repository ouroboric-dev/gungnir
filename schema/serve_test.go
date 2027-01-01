package schema

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// serveConfig is a config with the endpoints claude and home, and more after them.
func serveConfig(more string) (*Factory, error) {
	return parseEndpoints("  claude: {}\n  home: {url: \"http://127.0.0.1:8088/v1\", paid: false, models: {m: {context: 1, output: 1}}}\n" + more)
}

// refusal fails unless err holds every text of want.
func refusal(t *testing.T, what string, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no refusal, want one with %q", what, want)
		return
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%s: refused with %v, want %q in it", what, err, w)
		}
	}
}

func TestARunFile(t *testing.T) {
	f, err := serveConfig("")
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]Serve{
		"default: [home, claude]\nsteps: {implement-simplicity: claude, ui--review: home}\n": {
			Default: []string{"home", "claude"}, Steps: map[string]string{"implement-simplicity": "claude", "ui--review": "home"}},
		"default: [home]\n":              {Default: []string{"home"}},
		"steps: {implement: home}\n":     {Steps: map[string]string{"implement": "home"}},
		`{"default": ["claude"]}` + "\n": {Default: []string{"claude"}},
	} {
		got, err := ParseRunFile("run.yaml", []byte(text), f.Endpoints)
		if err != nil {
			t.Errorf("%s: ParseRunFile() = %v", text, err)
		} else if !reflect.DeepEqual(*got, want) {
			t.Errorf("%s: ParseRunFile() = %+v, want %+v", text, *got, want)
		}
	}
	for text, want := range map[string][]string{
		"":                                       {"run.yaml"},
		"{}\n":                                   {"run.yaml"},
		"default: []\n":                          {"/default"},
		"default: home\n":                        {"/default"},
		"default: [home, home]\n":                {"/default"},
		"default:\n":                             {"/default"},
		"steps: {}\n":                            {"/steps"},
		"steps: {implement: [home, claude]}\n":   {"/steps/implement"},
		"steps: {implement: }\n":                 {"/steps/implement"},
		"default: [home]\nreplace: {}\n":         {"replace"},
		"default: [home]\nroles: {}\n":           {"roles"},
		"default: [home]\nendpoints: {}\n":       {"endpoints"},
		"serve: {default: [home]}\n":             {"serve"},
		"default: [home]\n---\nsteps: {}\n":      {"more than one YAML document"},
		"default: [home]\ndefault: [claude]\n":   {"default"},
		"default: [home, away]\n":                {"run.yaml", "default", `"away"`, "claude, home"},
		"default: [openrouter]\n":                {"default", `"openrouter"`}, // known to ygg, but no entry of this config
		"default: [home]\nsteps: {plan: away}\n": {"run.yaml", "steps.plan", `"away"`, "claude, home"},
		"default: [Home]\n":                      {`"Home"`},
	} {
		_, err := ParseRunFile("run.yaml", []byte(text), f.Endpoints)
		refusal(t, text, err, want...)
	}
	// No graph has such a step. The refusal quotes the name, so that a line break in it starts no line of its own.
	for _, step := range []string{"", " ", "Implement", "-plan", "2nd", "plan spec", "plan_spec", "plan/spec", "plan\nspec", "plan\n"} {
		_, err := ParseRunFile("run.yaml", fmt.Appendf(nil, "steps: {%q: home}\n", step), f.Endpoints)
		refusal(t, fmt.Sprintf("the step %q", step), err, "run.yaml", "steps", fmt.Sprintf("%q", step), "not a step's name")
	}
	_, err = ParseRunFile("run.yaml", []byte("steps: {\"https://me:hunter2@h.example\": home}\n"), f.Endpoints)
	refusal(t, "an address for a step", err, "steps")
	if err != nil && strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the refusal shows the password: %v", err)
	}
	// An address pasted for a name does not give its password away.
	_, err = ParseRunFile("run.yaml", []byte("default: [\"https://me:hunter2@h.example\"]\n"), f.Endpoints)
	refusal(t, "an address", err, "default")
	if err != nil && strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the refusal shows the password: %v", err)
	}
	// A list that no file gave, as --serve home,,claude does.
	refusal(t, "an empty name", Serve{Default: []string{"home", ""}}.Check(f.Endpoints), "default", `""`)
	refusal(t, "a config with no endpoints", Serve{Default: []string{"home"}}.Check(nil), `"home"`, "none")
}

func TestTheStandingChoiceHasNoSteps(t *testing.T) {
	f, err := serveConfig("serve: {default: [home, claude]}\n")
	if err != nil {
		t.Fatalf("ParseFactory() = %v", err)
	}
	if f.Serve == nil || !reflect.DeepEqual(*f.Serve, Serve{Default: []string{"home", "claude"}}) {
		t.Errorf("Serve = %+v, want home and claude", f.Serve)
	}
	if f, err = serveConfig(""); err != nil || f.Serve != nil {
		t.Errorf("a config with no serve: %+v, %v", f, err)
	}
	for text, want := range map[string][]string{
		"serve: {default: [home], steps: {implement: home}}\n": {"/serve", "steps"},
		"serve: {}\n":                      {"/serve", "default"},
		"serve: {default: []}\n":           {"/serve/default"},
		"serve: [home]\n":                  {"/serve"},
		"serve:\n":                         {"/serve"},
		"serve: {default: [home, away]}\n": {"factory.yaml", "serve.default", `"away"`, "claude, home"},
		"serve: {default: [openrouter]}\n": {"serve.default", `"openrouter"`},
	} {
		_, err := serveConfig(text)
		refusal(t, text, err, want...)
	}
}

func TestReplaceIsWhole(t *testing.T) {
	f, err := serveConfig(sandboxBlock + `replace:
  acme/website:
    reviewer: {agent: opencode, model: glm-5}
    planner: {agent: claude-code, model: opus, reasoning: medium}
  software:
    reviewer: {agent: opencode, model: glimmer-1.5-30b, reasoning: "off"}
`)
	if err != nil {
		t.Fatalf("ParseFactory() = %v", err)
	}
	want := map[string]map[string]Choice{
		"acme/website": {"reviewer": {Agent: "opencode", Model: "glm-5"}, "planner": {Agent: "claude-code", Model: "opus", Reasoning: "medium"}},
		"software":     {"reviewer": {Agent: "opencode", Model: "glimmer-1.5-30b", Reasoning: "off"}},
	}
	if !reflect.DeepEqual(f.Replace, want) {
		t.Errorf("Replace = %+v, want %+v", f.Replace, want)
	}
	for entry, want := range map[string][]string{
		"{model: glm-5}":    {"/replace/a~1b/r", "agent"},
		"{agent: opencode}": {"/replace/a~1b/r", "model"},
		"{reasoning: high}": {"/replace/a~1b/r", "agent"},
		"{}":                {"/replace/a~1b/r", "agent"},
		"{agent: opencode, model: m, reasoning: max}":     {"/replace/a~1b/r/reasoning"},
		"{agent: opencode, model: m, endpoint: home}":     {"/replace/a~1b/r", "endpoint"},
		"{agent: opencode, model: m, inactivity: 1m}":     {"/replace/a~1b/r", "inactivity"},
		"{agent: codex, model: m}":                        {"replace.a/b.r.agent", `"codex"`, "claude-code, opencode, scripted"},
		"{agent: opencode, model: openrouter/z-ai/glm-5}": {"replace.a/b.r.model", `"openrouter/z-ai/glm-5"`, "no place"},
		"{agent: opencode, model: local/q}":               {"replace.a/b.r.model", "no place"},
		"{agent: opencode, model: GLM-5}":                 {"replace.a/b.r.model", "common name"},
		`{agent: opencode, model: ""}`:                    {"/replace/a~1b/r/model"},
	} {
		_, err := serveConfig(sandboxBlock + "replace: {a/b: {r: " + entry + "}}\n")
		refusal(t, entry, err, append(want, "factory.yaml")...)
	}
	for text, want := range map[string]string{
		"replace: {a/b/c: {r: {agent: opencode, model: m}}}\n": `"a/b/c"`,
		"replace: {A: {r: {agent: opencode, model: m}}}\n":     `"A"`,
		"replace: {a/b: {R: {agent: opencode, model: m}}}\n":   `"R"`,
		"replace: {a/b: {}}\n":                                 "/replace/a~1b",
		"replace: {}\n":                                        "/replace",
	} {
		_, err := serveConfig(sandboxBlock + text)
		refusal(t, text, err, want)
	}
	// A tool runs only in a sandbox, whoever chose it.
	_, err = serveConfig("replace: {a/b: {r: {agent: opencode, model: m}}}\n")
	refusal(t, "no sandbox", err, "replace.a/b.r", "opencode", "sandbox")
}
