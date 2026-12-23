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

const standaloneViewPack = `name: helheim-go
version: 0.1.0
needs: [s3]
settings:
  S3_BUCKET: { need: s3, format: "{host}:{port}" }
checks:
  lint: [go, vet, ./...]
  unit: [go, test, ./...]
leaf:
  description: the api
  template: templates/api
  first_commit: [LICENSE]
  implementer: prompts/implementer.md
  checks: [lint, unit]
  make: { lint: make-lint, test: make-test }
  standalone:
    template: templates/site
`

func TestPackStandaloneView(t *testing.T) {
	p, err := LoadPack(standaloneRealm(t, standaloneViewPack))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	v := p.Standalone()
	if v == p {
		t.Fatal("Standalone() returned the pack itself")
	}
	if len(v.Needs) != 0 || len(v.Settings) != 0 {
		t.Errorf("Needs = %v, Settings = %v; want none", v.Needs, v.Settings)
	}
	if _, ok := v.Settings["S3_BUCKET"]; ok {
		t.Error("view has S3_BUCKET")
	}
	if v.Leaf.Template != "templates/site" {
		t.Errorf("Leaf.Template = %q", v.Leaf.Template)
	}
	if !slices.Equal(v.Leaf.Checks, []string{"lint", "unit"}) {
		t.Errorf("Leaf.Checks = %v", v.Leaf.Checks)
	}
	if v.Leaf.Make == nil || *v.Leaf.Make != *p.Leaf.Make || v.Leaf.Make == p.Leaf.Make {
		t.Errorf("Leaf.Make = %+v", v.Leaf.Make)
	}
	if v.Leaf.Standalone != nil || p.Leaf.Standalone == nil {
		t.Error("Standalone of view must be nil and of the pack kept")
	}
}

func TestPackStandaloneViewCommands(t *testing.T) {
	src := strings.Replace(standaloneViewPack, "    template: templates/site\n",
		"    template: templates/site\n    checks: [lint, prerender]\n    commands: { lint: [golangci-lint, run], prerender: [/opt/ygg/checks/prerender.sh] }\n", 1)
	p, err := LoadPack(standaloneRealm(t, src))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	v := p.Standalone()
	if !slices.Equal(v.Checks["lint"], []string{"golangci-lint", "run"}) {
		t.Errorf("view lint = %v", v.Checks["lint"])
	}
	if !slices.Equal(v.Checks["prerender"], []string{"/opt/ygg/checks/prerender.sh"}) {
		t.Errorf("view prerender = %v", v.Checks["prerender"])
	}
	if !slices.Equal(v.Checks["unit"], []string{"go", "test", "./..."}) {
		t.Errorf("view unit = %v", v.Checks["unit"])
	}
	if !slices.Equal(p.Checks["lint"], []string{"go", "vet", "./..."}) {
		t.Errorf("pack lint = %v", p.Checks["lint"])
	}
	if _, ok := p.Checks["prerender"]; ok {
		t.Error("pack has prerender")
	}
	if !slices.Equal(v.Leaf.Checks, []string{"lint", "prerender"}) {
		t.Errorf("view Leaf.Checks = %v", v.Leaf.Checks)
	}
}

func TestPackStandaloneViewSharesNothing(t *testing.T) {
	src := strings.Replace(standaloneViewPack, "    template: templates/site\n",
		"    template: templates/site\n    needs: [s3]\n    settings: { PORT: { value: \"3000\" } }\n    checks: [lint]\n    commands: { lint: [golangci-lint, run] }\n", 1)
	p, err := LoadPack(standaloneRealm(t, src))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	checks := map[string][]string{}
	for k, c := range p.Checks {
		checks[k] = slices.Clone(c)
	}
	wantSettings := len(p.Settings)
	wantNeeds := slices.Clone(p.Needs)
	wantLeaf := slices.Clone(p.Leaf.Checks)
	wantSA := *p.Leaf.Standalone
	wantSACmd := slices.Clone(p.Leaf.Standalone.Commands["lint"])

	v := p.Standalone()
	v.Checks["new"] = []string{"x"}
	v.Checks["unit"][0] = "changed"
	v.Checks["lint"][0] = "changed"
	delete(v.Checks, "unit")
	v.Settings["NEW"] = PackSetting{Value: "1"}
	delete(v.Settings, "PORT")
	v.Leaf.Checks[0] = "changed"
	v.Needs[0] = "changed"
	v.Leaf.Make.Lint = "changed"
	v.Leaf.FirstCommit[0] = "changed"

	if len(p.Checks) != len(checks) {
		t.Errorf("pack Checks = %v", p.Checks)
	}
	for k, c := range checks {
		if !slices.Equal(p.Checks[k], c) {
			t.Errorf("pack Checks[%s] = %v, want %v", k, p.Checks[k], c)
		}
	}
	if len(p.Settings) != wantSettings || !slices.Equal(p.Needs, wantNeeds) || !slices.Equal(p.Leaf.Checks, wantLeaf) {
		t.Errorf("pack changed: %+v", p)
	}
	if p.Leaf.Standalone == nil || p.Leaf.Standalone.Template != wantSA.Template ||
		!slices.Equal(p.Leaf.Standalone.Commands["lint"], wantSACmd) || p.Leaf.Standalone.Settings["PORT"].Value != "3000" ||
		!slices.Equal(p.Leaf.Standalone.Needs, []string{"s3"}) {
		t.Errorf("pack Leaf.Standalone changed: %+v", p.Leaf.Standalone)
	}
	if p.Leaf.Make.Lint != "make-lint" || p.Leaf.FirstCommit[0] != "LICENSE" {
		t.Errorf("pack Leaf changed: %+v", p.Leaf)
	}
}

func TestPackStandaloneViewWithoutBlock(t *testing.T) {
	p, err := LoadPack(standaloneRealm(t, recipe))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if p.Standalone() != p {
		t.Error("pack without leaf.standalone: view is not the pack")
	}
	bare := &Pack{Name: "x"}
	if bare.Standalone() != bare {
		t.Error("pack without leaf: view is not the pack")
	}
}
