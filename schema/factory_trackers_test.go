package schema

import (
	"fmt"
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
		if len(f.Trackers) != 1 || f.Trackers[0] != want {
			t.Errorf("Trackers = %+v, want [%+v]", f.Trackers, want)
		}
	})
	t.Run("only required", func(t *testing.T) {
		f := parseTrackers(t, "trackers:\n  - project: p\n    kind: command\n    command: c\n")
		if len(f.Trackers) != 1 || f.Trackers[0] != (FactoryTracker{Project: "p", Kind: "command", Command: "c"}) {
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
		"no project":      {"trackers:\n  - kind: command\n    command: c\n", ""},
		"no kind":         {"trackers:\n  - project: p\n    command: c\n", ""},
		"no command":      {"trackers:\n  - project: p\n    kind: command\n", ""},
		"kind http":       {"trackers:\n  - project: p\n    kind: http\n    command: c\n", ""},
		"kind Command":    {"trackers:\n  - project: p\n    kind: Command\n    command: c\n", ""},
		"kind empty":      {"trackers:\n  - project: p\n    kind: \"\"\n    command: c\n", ""},
		"unknown token":   {"trackers:\n" + e + "    token: x\n", ""},
		"unknown type":    {"trackers:\n" + e + "    type: github\n", ""},
		"project empty":   {"trackers:\n  - project: \"\"\n    kind: command\n    command: c\n", ""},
		"command empty":   {"trackers:\n  - project: p\n    kind: command\n    command: \"\"\n", ""},
		"scope empty":     {"trackers:\n" + e + "    scope: \"\"\n", ""},
		"url empty":       {"trackers:\n" + e + "    url: \"\"\n", ""},
		"token_env empty": {"trackers:\n" + e + "    token_env: \"\"\n", ""},
		"token_env 1":     {"trackers:\n" + e + "    token_env: 1TOKEN\n", ""},
		"token_env dash":  {"trackers:\n" + e + "    token_env: ACME-TOKEN\n", ""},
		"token_env space": {"trackers:\n" + e + "    token_env: \"ghp abc\"\n", ""},
		"twice":           {"trackers:\n" + e + e, `trackers: project "github.com/acme/shop" is listed twice`},
		"both tokens":     {"trackers:\n" + e + "    token_env: ACME_TOKEN\n    token: {command: [op]}\n", `trackers: project "github.com/acme/shop" names both token_env and token`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFactory("factory.yaml", []byte(factoryHead+c.y), ad)
			if err == nil || !strings.Contains(err.Error(), "factory.yaml") || !strings.Contains(err.Error(), c.also) {
				t.Errorf("ParseFactory() = %v", err)
			}
		})
	}
}
