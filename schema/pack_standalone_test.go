package schema

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// standaloneRealm is recipeRealm with a second template, templates/site, that holds a LICENSE.
func standaloneRealm(t *testing.T, pack string) string {
	t.Helper()
	dir := recipeRealm(t, pack)
	if err := os.MkdirAll(filepath.Join(dir, "templates/site"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "templates/site/LICENSE"), []byte("licence\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "templates/file"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const standalonePack = `name: helheim-go
version: 0.1.0
checks:
  lint: [go, vet, ./...]
leaf:
  description: the site
  template: templates/api
  first_commit: [LICENSE]
  implementer: prompts/implementer.md
  checks: [lint]
  standalone:
    template: templates/site
    settings: { PORT: { value: "3000" } }
    checks: [lint, prerender]
    commands: { prerender: [/opt/ygg/checks/prerender.sh] }
`

func TestPackStandaloneBlockLoads(t *testing.T) {
	p, err := LoadPack(standaloneRealm(t, standalonePack))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	s := p.Leaf.Standalone
	if s == nil || s.Template != "templates/site" {
		t.Fatalf("Standalone = %+v", s)
	}
	if st := s.Settings["PORT"]; st.Value != "3000" || st.Form() != SettingValue {
		t.Errorf("Settings[PORT] = %+v", st)
	}
	if !slices.Equal(s.Checks, []string{"lint", "prerender"}) {
		t.Errorf("Checks = %v", s.Checks)
	}
	if c := s.Commands["prerender"]; !slices.Equal(c, []string{"/opt/ygg/checks/prerender.sh"}) {
		t.Errorf("Commands[prerender] = %v", c)
	}
}

func TestPackStandaloneTemplateRefused(t *testing.T) {
	block := func(b string) string {
		return strings.Replace(standalonePack, standalonePack[strings.Index(standalonePack, "  standalone:"):], "  standalone:\n"+b, 1)
	}
	cases := map[string]struct {
		pack  string
		words []string
	}{
		"an unknown key":          {block("    tmplate: templates/site\n"), []string{"tmplate"}},
		"no template":             {block("    checks: [lint]\n"), []string{"template"}},
		"an empty command list":   {block("    template: templates/site\n    commands: { lint: [] }\n"), []string{"lint"}},
		"an empty command":        {block("    template: templates/site\n    commands: { lint: [\"\"] }\n"), []string{"lint"}},
		"a template outside":      {block("    template: ../x\n"), []string{"leaf.standalone.template"}},
		"a template not there":    {block("    template: templates/none\n"), []string{"leaf.standalone.template"}},
		"a template that is file": {block("    template: templates/file\n"), []string{"leaf.standalone.template"}},
		"a first file missing":    {strings.Replace(block("    template: templates/site\n"), "[LICENSE]", "[NOTICE]", 1), []string{"first_commit", "NOTICE"}},
	}
	for name, c := range cases {
		dir := standaloneRealm(t, c.pack)
		if strings.Contains(c.pack, "[NOTICE]") {
			if err := os.WriteFile(filepath.Join(dir, "templates/api/NOTICE"), []byte("n\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, err := LoadPack(dir)
		if err == nil {
			t.Errorf("%s: LoadPack() = nil error", name)
			continue
		}
		for _, w := range c.words {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %q lacks %q", name, err, w)
			}
		}
	}
}

func TestPackStandaloneAndContract(t *testing.T) {
	y := strings.Replace(standalonePack, "  checks: [lint]\n  standalone", "  checks: [lint]\n  contract: openapi.yaml\n  standalone", 1)
	dir := standaloneRealm(t, y)
	if err := os.WriteFile(filepath.Join(dir, "templates/api/openapi.yaml"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadPack(dir)
	if err == nil || !strings.Contains(err.Error(), "leaf.contract") || !strings.Contains(err.Error(), "leaf.standalone") {
		t.Errorf("LoadPack() = %v; want an error naming leaf.contract and leaf.standalone", err)
	}
}

func TestPackStandaloneTemplateNeedNotHoldTheContractCopy(t *testing.T) {
	y := strings.Replace(standalonePack, "  checks: [lint]\n  standalone", "  checks: [lint]\n  contract_copy: {path: contracts/api.openapi.yaml, check: lint}\n  standalone", 1)
	dir := standaloneRealm(t, y)
	if err := os.MkdirAll(filepath.Join(dir, "templates/api/contracts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "templates/api/contracts/api.openapi.yaml"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPack(dir); err != nil {
		t.Errorf("LoadPack() = %v", err)
	}
}
