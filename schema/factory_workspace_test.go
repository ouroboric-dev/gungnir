package schema

import (
	"strings"
	"testing"
)

func TestWorkspaceKey(t *testing.T) {
	f, err := ParseFactory("factory.yaml", []byte(factoryHead+"workspace: example-studio\n"), ad)
	if err != nil {
		t.Fatalf("ParseFactory() = %v", err)
	}
	if f.Workspace != "example-studio" {
		t.Errorf("Workspace = %q, want example-studio", f.Workspace)
	}
	if f, err := ParseFactory("factory.yaml", []byte(factoryHead), ad); err != nil || f.Workspace != "" {
		t.Errorf("a config with no workspace = %q, %v", f.Workspace, err)
	}
	for name, v := range map[string]string{
		"upper case":      `Example`,
		"one letter a":    `a`,
		"api":             `api`,
		"leading dash":    `-x`,
		"a slash":         `x/y`,
		"33 characters":   strings.Repeat("x", 33),
		"an empty string": `""`,
	} {
		_, err := ParseFactory("factory.yaml", []byte(factoryHead+"workspace: "+v+"\n"), ad)
		if err == nil {
			t.Errorf("%s: ParseFactory() = nil error", name)
		} else if strings.Contains(err.Error(), "no complete budget caps") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidWorkspace(t *testing.T) {
	for name, want := range map[string]bool{
		"example-studio":        true,
		"x":                     true,
		"b":                     true,
		"a1-b2":                 true,
		strings.Repeat("x", 32): true,
		strings.Repeat("x", 33): false,
		"Example":               false,
		"a":                     false,
		"api":                   false,
		"-x":                    false,
		"1x":                    false,
		"x/y":                   false,
		"":                      false,
	} {
		if got := ValidWorkspace(name); got != want {
			t.Errorf("ValidWorkspace(%q) = %v, want %v", name, got, want)
		}
	}
}
