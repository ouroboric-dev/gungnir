package schema

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
)

const trackerFull = `trackers:
  - project: github.com/acme/shop
    kind: command
    command: bifrost-github
    scope: acme/shop
    url: https://api.github.com
    token_env: ACME_GITHUB_TOKEN
`

func parseTrackers(t *testing.T, y string) *Factory {
	t.Helper()
	f, err := ParseFactory("factory.yaml", []byte(factoryHead+y), ad)
	if err != nil {
		t.Fatalf("ParseFactory() = %v", err)
	}
	return f
}

func TestFactoryTrackers(t *testing.T) {
	t.Run("full entry", func(t *testing.T) {
		f := parseTrackers(t, trackerFull)
		want := FactoryTracker{Project: "github.com/acme/shop", Kind: "command", Command: "bifrost-github", Scope: "acme/shop", URL: "https://api.github.com", TokenEnv: "ACME_GITHUB_TOKEN"}
		if len(f.Trackers) != 1 || !reflect.DeepEqual(f.Trackers[0], want) {
			t.Errorf("Trackers = %+v, want [%+v]", f.Trackers, want)
		}
	})
	t.Run("only required", func(t *testing.T) {
		f := parseTrackers(t, "trackers:\n  - project: p\n    kind: command\n    command: c\n")
		if len(f.Trackers) != 1 || !reflect.DeepEqual(f.Trackers[0], FactoryTracker{Project: "p", Kind: "command", Command: "c"}) {
			t.Errorf("Trackers = %+v", f.Trackers)
		}
	})
	t.Run("order", func(t *testing.T) {
		f := parseTrackers(t, "trackers:\n  - {project: b, kind: command, command: c}\n  - {project: a, kind: command, command: c}\n")
		if len(f.Trackers) != 2 || f.Trackers[0].Project != "b" || f.Trackers[1].Project != "a" {
			t.Errorf("Trackers = %+v", f.Trackers)
		}
	})
	t.Run("none", func(t *testing.T) {
		if f := parseTrackers(t, ""); f.Trackers != nil {
			t.Errorf("Trackers = %+v, want nil", f.Trackers)
		}
	})
	t.Run("url not checked", func(t *testing.T) {
		parseTrackers(t, strings.Replace(trackerFull, "https://api.github.com", "not-a-url", 1))
	})
	t.Run("token_env name", func(t *testing.T) {
		parseTrackers(t, strings.Replace(trackerFull, "ACME_GITHUB_TOKEN", "YGG_TRACKER_TOKEN", 1))
	})
	t.Run("token_env value never held", func(t *testing.T) {
		for _, set := range []bool{true, false} {
			if set {
				t.Setenv("ACME_GITHUB_TOKEN", "made-up-value")
			}
			f := parseTrackers(t, trackerFull)
			if s := fmt.Sprintf("%+v", f); strings.Contains(s, "made-up-value") {
				t.Errorf("set=%v: factory holds the value: %s", set, s)
			}
		}
	})
	t.Run("projects differing in text load", func(t *testing.T) {
		for _, other := range []string{"github.com/acme/shop.git", "GitHub.com/acme/shop"} {
			f := parseTrackers(t, "trackers:\n  - {project: github.com/acme/shop, kind: command, command: c}\n  - {project: "+other+", kind: command, command: c}\n")
			if len(f.Trackers) != 2 {
				t.Errorf("%s: Trackers = %+v", other, f.Trackers)
			}
		}
	})
}

func TestFactoryRefusesABadTracker(t *testing.T) {
	const e = "  - project: github.com/acme/shop\n    kind: command\n    command: c\n"
	for name, c := range map[string]struct{ y, also string }{
		"no project":            {"trackers:\n  - kind: command\n    command: c\n", ""},
		"no kind":               {"trackers:\n  - project: p\n    command: c\n", ""},
		"no command":            {"trackers:\n  - project: p\n    kind: command\n", ""},
		"kind http":             {"trackers:\n  - project: p\n    kind: http\n    command: c\n", ""},
		"kind Command":          {"trackers:\n  - project: p\n    kind: Command\n    command: c\n", ""},
		"kind empty":            {"trackers:\n  - project: p\n    kind: \"\"\n    command: c\n", ""},
		"unknown token":         {"trackers:\n" + e + "    token: x\n", ""},
		"unknown type":          {"trackers:\n" + e + "    type: github\n", ""},
		"project empty":         {"trackers:\n  - project: \"\"\n    kind: command\n    command: c\n", ""},
		"command empty":         {"trackers:\n  - project: p\n    kind: command\n    command: \"\"\n", ""},
		"scope empty":           {"trackers:\n" + e + "    scope: \"\"\n", ""},
		"url empty":             {"trackers:\n" + e + "    url: \"\"\n", ""},
		"token_env empty":       {"trackers:\n" + e + "    token_env: \"\"\n", ""},
		"token_env 1":           {"trackers:\n" + e + "    token_env: 1TOKEN\n", ""},
		"token_env dash":        {"trackers:\n" + e + "    token_env: ACME-TOKEN\n", ""},
		"token_env space":       {"trackers:\n" + e + "    token_env: \"ghp abc\"\n", ""},
		"twice":                 {"trackers:\n" + e + e, `trackers: project "github.com/acme/shop" is listed twice`},
		"settings bool":         {"trackers:\n" + e + "    settings: {sync: true}\n", ""},
		"settings number":       {"trackers:\n" + e + "    settings: {pull_after: 5}\n", ""},
		"settings empty value":  {"trackers:\n" + e + "    settings: {run: \"\"}\n", ""},
		"settings null value":   {"trackers:\n" + e + "    settings: {run: null}\n", ""},
		"settings null":         {"trackers:\n" + e + "    settings:\n", ""},
		"settings list":         {"trackers:\n" + e + "    settings: [run]\n", ""},
		"settings value bell":   {"trackers:\n" + e + "    settings: {run: \"a\\ab\"}\n", "trackers[0].settings.run"},
		"settings value tab":    {"trackers:\n" + e + "    settings: {run: \"a\\tb\"}\n", "trackers[0].settings.run"},
		"settings value line":   {"trackers:\n" + e + "    settings: {run: \"a\\n\"}\n", "trackers[0].settings.run"},
		"settings value block":  {"trackers:\n" + e + "    settings:\n      run: |\n        host\n", "trackers[0].settings.run"},
		"settings value nul":    {"trackers:\n" + e + "    settings: {run: \"a\\0\"}\n", "trackers[0].settings.run"},
		"settings value del":    {"trackers:\n" + e + "    settings: {run: \"a\\x7f\"}\n", "trackers[0].settings.run"},
		"settings value c1":     {"trackers:\n" + e + "    settings: {run: \"a\\x9f\"}\n", "trackers[0].settings.run"},
		"settings value nel":    {"trackers:\n" + e + "    settings: {run: \"a\\N\"}\n", "trackers[0].settings.run"},
		"settings value u2028":  {"trackers:\n" + e + "    settings: {run: \"a\\L\"}\n", "trackers[0].settings.run"},
		"settings value spaces": {"trackers:\n" + e + "    settings: {run: \"   \"}\n", "trackers[0].settings.run"},
		"settings value nbsp":   {"trackers:\n" + e + "    settings: {run: \"\\_\\u3000 \"}\n", "trackers[0].settings.run"},
		"settings name second": {"trackers:\n" + e + "  - project: p\n    kind: command\n    command: c\n    settings: {run: host, Bad: x}\n",
			"trackers[1].settings"},
		"settings name not a text": {"trackers:\n" + e + "    settings: {1: x}\n", ""},
		"settings nested map":      {"trackers:\n" + e + "    settings: {run: {a: b}}\n", ""},
		"settings name upper":      {"trackers:\n" + e + "    settings: {Run: host}\n", "trackers[0].settings"},
		"settings name dash":       {"trackers:\n" + e + "    settings: {pull-after: 5m}\n", "trackers[0].settings"},
		"settings name digit":      {"trackers:\n" + e + "    settings: {1run: host}\n", "trackers[0].settings"},
		"settings name empty":      {"trackers:\n" + e + "    settings: {\"\": host}\n", "trackers[0].settings"},
		"settings name line":       {"trackers:\n" + e + "    settings: {\"run\\n\": host}\n", "trackers[0].settings"},
		"both tokens":              {"trackers:\n" + e + "    token_env: ACME_TOKEN\n    token: {command: [op]}\n", `trackers: project "github.com/acme/shop" names both token_env and token`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFactory("factory.yaml", []byte(factoryHead+c.y), ad)
			if err == nil || !strings.Contains(err.Error(), "factory.yaml") || !strings.Contains(err.Error(), c.also) {
				t.Errorf("ParseFactory() = %v", err)
			}
		})
	}
}

// The two entries that the how-to page of the beads adapter shows are cases here (beads-adapter-container T008).
func TestFactoryTrackerSettings(t *testing.T) {
	const head = "trackers:\n  - project: github.com/acme/shop\n    kind: command\n    command: bifrost-beads\n    scope: /srv/tracker\n"
	for name, c := range map[string]struct {
		y    string
		want map[string]string
	}{
		"two texts": {"    settings: {run: container, sync: yes}\n", map[string]string{"run": "container", "sync": "yes"}},
		"the host way": {"    settings:\n      run: host\n      sync: yes\n      remote: git+ssh://git@github.com/acme/tracker.git\n",
			map[string]string{"run": "host", "sync": "yes", "remote": "git+ssh://git@github.com/acme/tracker.git"}},
		"the container way": {"    settings:\n      run: container\n      image: localhost/acme-beads:bd1.4.2\n      remote: git+ssh://git@github.com/acme/tracker.git\n" +
			"      socket: /srv/agent/agent.sock\n      fingerprint: SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n",
			map[string]string{"run": "container", "image": "localhost/acme-beads:bd1.4.2", "remote": "git+ssh://git@github.com/acme/tracker.git",
				"socket": "/srv/agent/agent.sock", "fingerprint": "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}},
		"a word that yaml 1.1 reads as a boolean stays text": {"    settings: {sync: no}\n", map[string]string{"sync": "no"}},
		"spaces inside and around a text":                    {"    settings: {run: \" a b \\u00e9 \"}\n", map[string]string{"run": " a b é "}},
		"a number in quotes":                                 {"    settings: {pull_after: \"0\", a_2: x}\n", map[string]string{"pull_after": "0", "a_2": "x"}},
		"gungnir knows no name":                              {"    settings: {anything: at all}\n", map[string]string{"anything": "at all"}},
		"an empty map":                                       {"    settings: {}\n", map[string]string{}},
		"none":                                               {"", nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := parseTrackers(t, head+c.y)
			if got := f.Trackers[0].Settings; !maps.Equal(got, c.want) {
				t.Errorf("Settings = %v, want %v", got, c.want)
			}
		})
	}
	t.Run("not in an umbrella", func(t *testing.T) {
		_, err := ParseUmbrella("umbrella.yaml", []byte(trackerFile("beads", "  settings: {run: container}\n")))
		if err == nil || !strings.Contains(err.Error(), "umbrella.yaml") || !strings.Contains(err.Error(), "settings") {
			t.Errorf("ParseUmbrella() = %v", err)
		}
	})
}
