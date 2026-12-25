package schema

import (
	"slices"
	"strings"
	"testing"
)

const credentialsFull = `credentials:
  claude: {command: [op, read, x]}
  openrouter: {command: [op]}
`

const trackerToken = `trackers:
  - project: github.com/acme/shop
    kind: command
    command: bifrost-github
    token: {command: [op, read, x]}
`

func TestFactoryCredentials(t *testing.T) {
	want := []string{"op", "read", "x"}
	t.Run("both credentials", func(t *testing.T) {
		f := parseTrackers(t, credentialsFull)
		if got := f.Credentials[CredentialClaude].Command; !slices.Equal(got, want) {
			t.Errorf("claude command = %q, want %q", got, want)
		}
		if got := f.Credentials["openrouter"].Command; !slices.Equal(got, []string{"op"}) || CredentialOpenRouter != "openrouter" {
			t.Errorf("openrouter command = %q", got)
		}
	})
	t.Run("tracker token", func(t *testing.T) {
		f := parseTrackers(t, trackerToken)
		if len(f.Trackers) != 1 || f.Trackers[0].Token == nil || !slices.Equal(f.Trackers[0].Token.Command, want) {
			t.Errorf("Trackers = %+v", f.Trackers)
		}
	})
	t.Run("none", func(t *testing.T) {
		if f := parseTrackers(t, ""); f.Credentials != nil {
			t.Errorf("Credentials = %+v, want nil", f.Credentials)
		}
	})
}

func TestFactoryRefusesABadCredential(t *testing.T) {
	const token = "trackers:\n  - project: p\n    kind: command\n    command: c\n    token: "
	for name, c := range map[string]struct{ y, also string }{
		"unknown credential":  {"credentials: {github: {command: [op]}}\n", "credentials.github"},
		"credentials null":    {"credentials:\n", "credentials"},
		"source null":         {"credentials: {claude: }\n", "credentials.claude"},
		"source a list":       {"credentials: {claude: [op]}\n", "credentials.claude"},
		"no command":          {"credentials: {claude: {}}\n", "credentials.claude"},
		"command a string":    {"credentials: {claude: {command: op read x}}\n", "credentials.claude.command"},
		"command empty":       {"credentials: {claude: {command: []}}\n", "credentials.claude.command"},
		"empty string":        {"credentials: {claude: {command: [op, \"\"]}}\n", "credentials.claude.command.1"},
		"not a string":        {"credentials: {openrouter: {command: [op, 1]}}\n", "credentials.openrouter.command.1"},
		"key beside command":  {"credentials: {claude: {command: [op], shell: true}}\n", "credentials.claude.shell"},
		"token no command":    {token + "{}\n", "/trackers/0/token"},
		"token command empty": {token + "{command: []}\n", "/trackers/0/token/command"},
		"token empty string":  {token + "{command: [\"\"]}\n", "/trackers/0/token/command/0"},
		"token key beside":    {token + "{command: [op], env: X}\n", "/trackers/0/token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFactory("factory.yaml", []byte(factoryHead+c.y), ad)
			if err == nil || !strings.Contains(err.Error(), "factory.yaml") || !strings.Contains(err.Error(), c.also) {
				t.Errorf("ParseFactory() = %v, want %q", err, c.also)
			}
		})
	}
}

func TestFactoryNamesCredentialCommand(t *testing.T) {
	const plain = "trackers:\n  - {project: p, kind: command, command: c, token_env: ACME_TOKEN}\n"
	for name, c := range map[string]struct {
		y    string
		want bool
	}{
		"credential":        {credentialsFull, true},
		"tracker token":     {trackerToken, true},
		"second tracker":    {plain + "  - {project: q, kind: command, command: c, token: {command: [op]}}\n", true},
		"neither":           {"", false},
		"token_env only":    {plain, false},
		"empty credentials": {"credentials: {}\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := parseTrackers(t, c.y).NamesCredentialCommand(); got != c.want {
				t.Errorf("NamesCredentialCommand() = %v, want %v", got, c.want)
			}
		})
	}
}

// A key under credentials that is an address with a password is named without the password, in the schema's own words
// and in the dotted key.
func TestFactoryHidesAPasswordInACredentialKey(t *testing.T) {
	for _, y := range []string{
		"credentials: {\"https://me:word@host/a\": {command: [op]}}\n",
		"credentials: {claude: {command: [op], \"https://me:wo/word@host/a\": x}}\n",
	} {
		_, err := ParseFactory("factory.yaml", []byte(factoryHead+y), ad)
		if err == nil || strings.Contains(err.Error(), "word") || !strings.Contains(err.Error(), "key: credentials.") || strings.Count(err.Error(), "://…@host/a") != 2 {
			t.Errorf("%s: err = %v", y, err)
		}
	}
}
