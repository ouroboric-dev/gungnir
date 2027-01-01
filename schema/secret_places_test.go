package schema

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
)

// pastedToken is a made-up credential in the form of a real one: letters of both cases, digits and dashes.
func pastedToken() string { return "sk-ant-api03-" + rand.Text() + "-" + strings.ToLower(rand.Text()) }

// shows reports whether text holds the token, or a part of it that is long enough to be one.
func shows(text, token string) bool {
	for i := 0; i+12 <= len(token); i++ {
		if strings.Contains(text, token[i:i+12]) {
			return true
		}
	}
	return false
}

// A token that is pasted where the name of a variable, a command or an endpoint belongs is in no message. Each message
// names the key and says why the value is not there.
func TestNoMessageShowsAPastedToken(t *testing.T) {
	const tracker = "trackers:\n  - {project: p, kind: command, command: c}\n  - {project: q, kind: command, command: c, "
	const home = "endpoints:\n  home: {url: \"http://127.0.0.1:1/v1\", paid: false, "
	type place struct {
		text string // %s is where the token is pasted
		want []string
	}
	const hidden = "not shown"
	config := map[string]place{
		"token_env":                 {tracker + "token_env: %s}\n", []string{"trackers[1].token_env", "environment variable", "letters, digits and _", hidden}},
		"token_env, two lines":      {tracker + "token_env: \"%s\\nx\"}\n", []string{"trackers[1].token_env", hidden}},
		"a key of a tracker":        {tracker + "%s: x}\n", []string{"trackers[1]", "token_env", "token", hidden}},
		"a tracker's key alone":     {tracker + "%s}\n", []string{"trackers[1]", hidden}},
		"a key of token":            {tracker + "token: {%s: x}}\n", []string{"trackers[1].token", "command", hidden}},
		"a key beside command":      {tracker + "token: {command: [op], %s: x}}\n", []string{"trackers[1].token", "command", hidden}},
		"token":                     {tracker + "token: %s}\n", []string{"/trackers/1/token"}},
		"token's command as a text": {tracker + "token: {command: %s}}\n", []string{"/trackers/1/token/command"}},
		"token's command as a map":  {tracker + "token: {command: [{%s: x}]}}\n", []string{"/trackers/1/token/command/0"}},
		"env of an endpoint":        {home + "credential: {env: %s}}\n", []string{"endpoints.home.credential.env", "letters, digits and _", hidden}},
		"a key of a credential":     {home + "credential: {%s: x}}\n", []string{"endpoints.home.credential", hidden}},
		"credential":                {home + "credential: %s}\n", []string{"endpoints.home.credential"}},
		"a credential's command":    {home + "credential: {command: %s}}\n", []string{"endpoints.home.credential.command"}},
		"a key of an endpoint":      {home + "%s: x}\n", []string{"endpoints.home", hidden}},
		"an endpoint's name":        {"endpoints:\n  %s: {}\n", []string{"endpoints", "is not an endpoint's name", "lower case letters", hidden}},
		"serve":                     {home + "}\nserve: {default: [home, %s]}\n", []string{"serve.default", "entry 2", "it has: home", hidden}},
	}
	run := map[string]place{
		"default":        {"default: [home, %s]\n", []string{"run.yaml", "default", "entry 2", "it has: claude, home", hidden}},
		"a step's place": {"steps: {plan: %s}\n", []string{"run.yaml", "steps.plan", "it has: claude, home", hidden}},
	}
	check := func(name string, p place, parse func([]byte) error) {
		token := pastedToken()
		err := parse([]byte(strings.ReplaceAll(p.text, "%s", token)))
		if err == nil {
			t.Errorf("%s: no refusal", name)
			return
		}
		if shows(err.Error(), token) {
			t.Errorf("%s: the message shows the token: %v", name, strings.ReplaceAll(err.Error(), token, "<the token>"))
		}
		for _, w := range p.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: the message lacks %q", name, w)
			}
		}
	}
	for name, p := range config {
		check(name, p, func(data []byte) error {
			_, err := ParseFactory("factory.yaml", append([]byte(factoryHead), data...), ad)
			return err
		})
		check(name+", in the config of an old run", p, func(data []byte) error {
			_, err := ParseFactoryOfOldRun("factory.yaml", append([]byte(factoryHead), data...), ad)
			return err
		})
	}
	f, err := serveConfig("")
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range run {
		check(name, p, func(data []byte) error {
			_, err := ParseRunFile("run.yaml", data, f.Endpoints)
			return err
		})
	}
	// The search finds a token that is there, whole or cut.
	token := pastedToken()
	if !shows(fmt.Sprintf("at '/x': '%s' does not match", token), token) || !shows(token[5:20], token) {
		t.Error("the search finds no token where one is")
	}
}

// A name that is only wrong still gets a message that helps.
func TestAnHonestWrongNameIsShown(t *testing.T) {
	const tracker = "trackers:\n  - {project: q, kind: command, command: c, "
	for text, want := range map[string]string{
		tracker + "type: github}\n":                 "'type'",
		tracker + "tokenenv: A}\n":                  "'tokenenv'",
		tracker + "token: {command: [op], env: X}}": "'env'",
		"endpoints: {My_Server: {}}\n":              `"My_Server"`,
		"serve: {default: [openrouter]}\n":          `"openrouter"`,
	} {
		_, err := ParseFactory("factory.yaml", []byte(factoryHead+text), ad)
		refusal(t, text, err, want)
	}
}
