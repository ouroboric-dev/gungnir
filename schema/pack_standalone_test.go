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

// standaloneWith is standalonePack with its standalone block's lines after the template replaced by body, and the
// top-level checks and leaf lines extended by extraChecks and extraLeaf.
func standaloneWith(body, extraChecks, extraLeaf string, top ...string) string {
	y := standalonePack[:strings.Index(standalonePack, "    settings:")] + body
	y = strings.Replace(y, "checks:\n  lint: [go, vet, ./...]\n", "checks:\n  lint: [go, vet, ./...]\n"+extraChecks, 1)
	y = strings.Replace(y, "  standalone:\n", extraLeaf+"  standalone:\n", 1)
	if len(top) > 0 {
		y = strings.Replace(y, "leaf:\n", top[0]+"leaf:\n", 1)
	}
	return y
}

func TestPackStandaloneShapeRefused(t *testing.T) {
	cases := map[string]struct {
		pack  string
		words []string
	}{
		"an unknown need": {standaloneWith("    needs: [redis]\n", "", ""), []string{"redis", "leaf.standalone.needs", "s3"}},
		"a need twice":    {standaloneWith("    needs: [s3, s3]\n", "", ""), []string{"s3", "twice"}},
		"a setting's need not in standalone needs": {standaloneWith("    settings: {S3_BUCKET: {need: s3, format: \"{host}\"}}\n", "", "", "needs: [s3]\n"), []string{"settings", "S3_BUCKET", "s3"}},
		"a consumes setting":                       {standaloneWith("    settings: {API: {consumes: api, format: \"{host}\"}}\n", "", ""), []string{"API", "consumes no leaf"}},
		"a path placeholder":                       {standaloneWith("    needs: [s3]\n    settings: {S3_BUCKET: {need: s3, format: \"{path}\"}}\n", "", ""), []string{"S3_BUCKET", "{path}"}},
		"a multi-line lint":                        {standaloneWith("    make: {lint: \"a\\nb\", test: t}\n", "", ""), []string{"leaf.standalone.make.lint", "one command line"}},
		"a multi-line test":                        {standaloneWith("    make: {lint: l, test: \"t\\nu\"}\n", "", ""), []string{"leaf.standalone.make.test", "one command line"}},
		"an undefined check":                       {standaloneWith("    checks: [nope]\n", "", ""), []string{"nope"}},
		"a check twice":                            {standaloneWith("    checks: [lint, lint]\n", "", ""), []string{"lint", "twice"}},
		"captures out":                             {standaloneWith("    checks: [lint]\n", "  shots: [x]\n", "  captures: shots\n"), []string{"captures", "shots"}},
		"contract_copy out":                        {standaloneWith("    checks: [lint]\n", "  compare: [x]\n", "  contract_copy: {path: LICENSE, check: compare}\n"), []string{"contract_copy", "compare"}},
		"renders in":                               {standaloneWith("    checks: [lint]\n", "", "  ui: true\n  renders: lint\n"), []string{"renders", "lint"}},
	}
	for name, c := range cases {
		dir := standaloneRealm(t, c.pack)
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

func TestPackStandaloneShapeLoads(t *testing.T) {
	cases := map[string]string{
		"a need with no top-level needs":  standaloneWith("    needs: [s3]\n", "", ""),
		"a ladder check only in commands": standaloneWith("    checks: [lint, prerender]\n    commands: {prerender: [x]}\n", "", ""),
		"an unused command":               standaloneWith("    checks: [lint]\n    commands: {spare: [x]}\n", "", ""),
		"a ladder of the leaf":            standaloneWith("", "  shots: [x]\n", "  captures: lint\n"),
		"a make":                          standaloneWith("    make: {lint: l, test: t}\n", "", ""),
		"a need setting":                  standaloneWith("    needs: [s3]\n    settings: {S3_BUCKET: {need: s3, format: \"{host}\"}}\n", "", ""),
		"renders outside the ladder":      standaloneWith("    checks: [lint]\n", "  draw: [x]\n", "  ui: true\n  renders: draw\n"),
	}
	for name, y := range cases {
		if _, err := LoadPack(standaloneRealm(t, y)); err != nil {
			t.Errorf("%s: LoadPack() = %v", name, err)
		}
	}
}
