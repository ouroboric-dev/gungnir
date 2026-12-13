package schema

import (
	"strings"
	"testing"
)

// settingsPack is a build realm's pack with the given settings block (and nothing that makes it a runtime realm).
func settingsPack(settings string) string {
	return "needs: [postgres]\nsettings:\n" + settings
}

func TestPackSettingsFourForms(t *testing.T) {
	p, err := LoadPack(writePack(t, settingsPack(`  PORT: {value: "8080"}
  DATABASE_URL: {need: postgres, format: "postgres://postgres@{host}:{port}/app?sslmode=disable"}
  API_URL: {consumes: api, format: "http://{host}:{port}"}
  KEY: {secret: true}
`)))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	want := map[string]SettingForm{"PORT": SettingValue, "DATABASE_URL": SettingNeed, "API_URL": SettingConsumes, "KEY": SettingSecret}
	for name, form := range want {
		if got := p.Settings[name].Form(); got != form {
			t.Errorf("%s: Form() = %q, want %q", name, got, form)
		}
	}
	if p.Settings["PORT"].Value != "8080" || p.Settings["DATABASE_URL"].Need != "postgres" || p.Settings["API_URL"].Consumes != "api" || !p.Settings["KEY"].Secret {
		t.Errorf("Settings = %+v", p.Settings)
	}
	if got := p.Settings["DATABASE_URL"].Expand("db", 5432); got != "postgres://postgres@db:5432/app?sslmode=disable" {
		t.Errorf("Expand() = %q", got)
	}
	if got := p.Settings["API_URL"].Expand("api", 8080); got != "http://api:8080" {
		t.Errorf("Expand() = %q", got)
	}
	if got := p.Settings["KEY"].Expand("h", 1); got != "" {
		t.Errorf("Expand() of a secret = %q, want empty", got)
	}
	if got := p.Settings["API_URL"].Expand("{port}", 1); got != "http://{port}:1" {
		t.Errorf("Expand() with {port} in the host = %q, want one pass", got)
	}
	if got := p.Settings["PORT"].Expand("h", 1); got != "8080" {
		t.Errorf("Expand() of a value = %q", got)
	}
}

func TestPackSettingsRefused(t *testing.T) {
	for name, c := range map[string]struct{ pack, want string }{
		"an unknown need":       {settingsPack("  X: {need: s3, format: \"{host}\"}\n"), `names need "s3", which is not in needs`},
		"another placeholder":   {settingsPack("  X: {need: postgres, format: \"{user}@{host}\"}\n"), "{user}"},
		"a stray brace":         {settingsPack("  X: {consumes: api, format: \"{host\"}\n"), "brace"},
		"a setting of no form":  {settingsPack("  X: {}\n"), "/settings/X"},
		"a mix of forms":        {settingsPack("  X: {value: \"1\", secret: true}\n"), "/settings/X"},
		"a need and a consumes": {settingsPack("  X: {need: postgres, consumes: api, format: \"{host}\"}\n"), "/settings/X"},
		"a need with no format": {settingsPack("  X: {need: postgres}\n"), "/settings/X"},
		"a secret of false":     {settingsPack("  X: {secret: false}\n"), "/settings/X"},
		"a lower case name":     {settingsPack("  port: {value: \"1\"}\n"), "port"},
		"a runtime pack":        {"provides: {postgres: postgres}\nservices:\n  postgres:\n    image: " + localImage + "\n    ports: [5432]\nsettings:\n  X: {value: \"1\"}\n", "settings belongs to a build realm"},
		"a compose_version one": {"compose_version: 2.40.3\nsettings:\n  X: {value: \"1\"}\n", "settings belongs to a build realm"},
	} {
		if _, err := LoadPack(writePack(t, c.pack)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error containing %q", name, err, c.want)
		}
	}
}

func TestLeafMake(t *testing.T) {
	withMake := func(m string) string {
		return strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  make: "+m+"\n", 1)
	}
	p, err := LoadPack(recipeRealm(t, withMake(`{lint: "go vet ./...", test: "go test ./..."}`)))
	if err != nil || p.Leaf.Make == nil || p.Leaf.Make.Lint != "go vet ./..." || p.Leaf.Make.Test != "go test ./..." {
		t.Fatalf("LoadPack() = %+v, %v", p, err)
	}
	if p, err := LoadPack(recipeRealm(t, recipe)); err != nil || p.Leaf.Make != nil {
		t.Errorf("a recipe with no make = %+v, %v", p, err)
	}
	for name, c := range map[string]struct{ make, want string }{
		"no lint":         {`{test: "go test ./..."}`, "missing property 'lint'"},
		"no test":         {`{lint: "go vet ./..."}`, "missing property 'test'"},
		"an empty lint":   {`{lint: "", test: "t"}`, "/leaf/make/lint"},
		"a blank test":    {`{lint: "l", test: "  "}`, "must be one command line"},
		"two lines":       {`{lint: "a\nb", test: "t"}`, "must be one command line"},
		"an unknown key":  {`{lint: l, test: t, fmt: f}`, "additional properties 'fmt'"},
		"a list of lines": {`{lint: [a], test: t}`, "/leaf/make/lint"},
	} {
		if _, err := LoadPack(recipeRealm(t, withMake(c.make))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error containing %q", name, err, c.want)
		}
	}
	if _, err := LoadPack(recipeRealm(t, withMake(`{lint: l, test: t}`)+"provides: {postgres: postgres}\n")); err == nil || !strings.Contains(err.Error(), "runtime realm provides no leaf") {
		t.Errorf("a runtime pack with a leaf (and leaf.make) = %v, want the leaf-with-provides refusal", err)
	}
}
