package schema

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// leaf.captures names the check of the ladder that photographs screens (delta §9.4).
func TestCapturesNamesACheckOfTheLeaf(t *testing.T) {
	ui := strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: unit\n", 1)
	p, err := LoadPack(recipeRealm(t, ui))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if p.Leaf.Captures != "unit" {
		t.Errorf("Captures = %q, want unit", p.Leaf.Captures)
	}
	if p, err = LoadPack(recipeRealm(t, recipe)); err != nil || p.Leaf.Captures != "" {
		t.Errorf("a leaf with no captures: %v, %q", err, p.Leaf.Captures)
	}
	extra := strings.Replace(recipe, "checks:\n  lint:", "checks:\n  shots: [echo, shots]\n  lint:", 1)
	for name, c := range map[string]struct{ pack, want string }{
		"a check the pack does not define": {strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: shots\n", 1), "leaf.captures names \"shots\", which is not in leaf.checks"},
		"a check the leaf does not run":    {strings.Replace(extra, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: shots\n", 1), "leaf.captures names \"shots\", which is not in leaf.checks"},
		"a name that is not a check name":  {strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: Unit\n", 1), "captures"},
		"captures with no leaf":            {"name: x\nversion: 0.1.0\ncaptures: unit\n", "captures"},
	} {
		if _, err := LoadPack(recipeRealm(t, c.pack)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error containing %q", name, err, c.want)
		}
	}
}

// leaf.renders names the check that draws prototype pages, for the rendered check of a UI design (change
// ui-design-quality): a key of the pack's checks that is no rung of the ladder, in a realm whose leaf has a user
// interface. A realm with none draws nothing.
func TestARealmNamesTheCheckThatDrawsPrototypes(t *testing.T) {
	drawn := strings.Replace(recipe, "  unit: [go, test, ./...]\n", "  unit: [go, test, ./...]\n  draw: [draw-pages]\n", 1)
	web := strings.Replace(drawn, "  description: the api\n", "  description: the web\n  ui: true\n", 1)
	renders := func(pack, check string) string {
		return strings.Replace(pack, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  renders: "+check+"\n", 1)
	}
	p, err := LoadPack(recipeRealm(t, renders(web, "draw")))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if p.Leaf.Renders != "draw" || slices.Contains(p.Leaf.Checks, "draw") {
		t.Errorf("Renders = %q, Checks = %q; want draw, which is no rung of the ladder", p.Leaf.Renders, p.Leaf.Checks)
	}
	both := strings.Replace(renders(web, "draw"), "  renders: draw\n", "  renders: draw\n  captures: unit\n", 1)
	if p, err = LoadPack(recipeRealm(t, both)); err != nil || p.Leaf.Renders != "draw" || p.Leaf.Captures != "unit" {
		t.Errorf("renders beside captures: %v, %+v", err, p)
	}
	if p, err = LoadPack(recipeRealm(t, web)); err != nil || p.Leaf.Renders != "" {
		t.Errorf("a leaf with no renders: %v, %+v", err, p)
	}
	refused := map[string]struct{ pack, want string }{
		"a check the pack does not define": {renders(web, "shots"), "leaf.renders names \"shots\", which the pack doesn't define under checks"},
		"a rung of the ladder":             {renders(web, "unit"), "leaf.renders names \"unit\", which is in leaf.checks: the check that draws prototype pages is not a rung of the ladder"},
		"a leaf with no user interface":    {renders(drawn, "draw"), "leaf.renders names \"draw\", and leaf.ui is not true: only a leaf with a user interface draws prototype pages"},
		"a leaf that says ui: false":       {renders(strings.Replace(web, "ui: true", "ui: false", 1), "draw"), "and leaf.ui is not true"},
		"a name that is not a check name":  {renders(web, "Draw"), "renders"},
		"renders with no leaf":             {"name: x\nversion: 0.1.0\nrenders: draw\n", "renders"},
	}
	for name, c := range refused {
		if _, err := LoadPack(recipeRealm(t, c.pack)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error naming %q", name, err, c.want)
		}
	}
}

// leaf.contract names the contract file a leaf owns, a file of its template; leaf.contract_copy names where a leaf keeps
// its copy of the contract of a leaf it consumes, a file of its template too, and the check of the ladder that compares
// the copy with that contract (change contract-input).
func TestARealmNamesTheContractItOwnsAndTheCopyItKeeps(t *testing.T) {
	withFile := func(t *testing.T, pack, file string) string {
		dir := recipeRealm(t, pack)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, "templates/api", file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "templates/api", file), []byte("openapi: 3.1.0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	owns := strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  contract: openapi.yaml\n", 1)
	p, err := LoadPack(withFile(t, owns, "openapi.yaml"))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if p.Leaf.Contract != "openapi.yaml" || p.Leaf.ContractCopy != nil {
		t.Errorf("Contract = %q, ContractCopy = %+v; want openapi.yaml and none", p.Leaf.Contract, p.Leaf.ContractCopy)
	}
	copies := strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  contract_copy: { path: contracts/api.openapi.yaml, check: unit }\n", 1)
	if p, err = LoadPack(withFile(t, copies, "contracts/api.openapi.yaml")); err != nil || p.Leaf.ContractCopy == nil ||
		p.Leaf.ContractCopy.Path != "contracts/api.openapi.yaml" || p.Leaf.ContractCopy.Check != "unit" || p.Leaf.Contract != "" {
		t.Errorf("a leaf that keeps a copy: %v, %+v", err, p)
	}
	if p, err = LoadPack(recipeRealm(t, recipe)); err != nil || p.Leaf.Contract != "" || p.Leaf.ContractCopy != nil {
		t.Errorf("a leaf with neither: %v, %+v", err, p)
	}
	extra := strings.Replace(recipe, "checks:\n  lint:", "checks:\n  diff: [oasdiff]\n  lint:", 1)
	refused := map[string]struct{ pack, file, want string }{
		"a contract the template lacks": {owns, "other.yaml", "leaf.contract \"openapi.yaml\" must be a regular file of the template templates/api"},
		"a contract outside the leaf": {strings.Replace(owns, "contract: openapi.yaml", "contract: ../openapi.yaml", 1), "openapi.yaml",
			"leaf.contract \"../openapi.yaml\" must be a path inside the leaf"},
		"a copy the template lacks": {copies, "other.yaml", "leaf.contract_copy.path \"contracts/api.openapi.yaml\" must be a regular file of the template templates/api"},
		"a copy outside the leaf": {strings.Replace(copies, "path: contracts/api.openapi.yaml", "path: /contracts/api.openapi.yaml", 1), "contracts/api.openapi.yaml",
			"leaf.contract_copy.path \"/contracts/api.openapi.yaml\" must be a path inside the leaf"},
		"a check the leaf does not run": {strings.Replace(extra, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  contract_copy: { path: contracts/api.openapi.yaml, check: diff }\n", 1),
			"contracts/api.openapi.yaml", "leaf.contract_copy.check names \"diff\", which is not in leaf.checks"},
		"a copy with no check":  {strings.Replace(copies, ", check: unit", "", 1), "contracts/api.openapi.yaml", "check"},
		"a copy with no path":   {strings.Replace(copies, "path: contracts/api.openapi.yaml, ", "", 1), "contracts/api.openapi.yaml", "path"},
		"contract with no leaf": {"name: x\nversion: 0.1.0\ncontract: openapi.yaml\n", "openapi.yaml", "contract"},
	}
	for name, c := range refused {
		if _, err := LoadPack(withFile(t, c.pack, c.file)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error naming %q", name, err, c.want)
		}
	}
}
