package schema

import (
	"slices"
	"strings"
	"testing"
)

const trackerToken = `trackers:
  - project: github.com/acme/shop
    kind: command
    command: bifrost-github
    token: {command: [op, read, x]}
`

func TestFactoryTrackerToken(t *testing.T) {
	want := []string{"op", "read", "x"}
	t.Run("tracker token", func(t *testing.T) {
		f := parseTrackers(t, trackerToken)
		if len(f.Trackers) != 1 || f.Trackers[0].Token == nil || !slices.Equal(f.Trackers[0].Token.Command, want) {
			t.Errorf("Trackers = %+v", f.Trackers)
		}
	})
}

func TestFactoryRefusesABadTrackerToken(t *testing.T) {
	const token = "trackers:\n  - project: p\n    kind: command\n    command: c\n    token: "
	for name, c := range map[string]struct{ y, also string }{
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
		"tracker token":  {trackerToken, true},
		"second tracker": {plain + "  - {project: q, kind: command, command: c, token: {command: [op]}}\n", true},
		"neither":        {"", false},
		"token_env only": {plain, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := parseTrackers(t, c.y).NamesCredentialCommand(); got != c.want {
				t.Errorf("NamesCredentialCommand() = %v, want %v", got, c.want)
			}
		})
	}
}

// A key inside a model of an endpoint that is an address with a password is named without the password, in the schema's
// own words and in the dotted key.
func TestFactoryHidesAPasswordInAKeyOfAnEndpoint(t *testing.T) {
	_, err := ParseFactory("factory.yaml", []byte(factoryHead+"endpoints: {home: {url: http://localhost, paid: false, models: {m: {\"https://me:wo/word@host/a\": x}}}}\n"), ad)
	if err == nil || strings.Contains(err.Error(), "word") || !strings.Contains(err.Error(), "endpoints.home.models.m.") || strings.Count(err.Error(), "://…@host/a") != 2 {
		t.Errorf("err = %v", err)
	}
}
