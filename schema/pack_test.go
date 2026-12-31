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

// A realm's scenarios block names the acceptance check that runs the scenarios, a command list, and the file of its
// step patterns, a regular file of the realm whose every pattern is of the subset (change
// binding-contract-and-scenarios). The scenarios run on the realm's acceptance stack, so only a realm with a leaf
// recipe and an acceptance stack sets it.
func TestARealmNamesItsScenariosCheckAndStepPatterns(t *testing.T) {
	const stack = "sandbox:\n  stack: " + pgImage + "\n  acceptance:\n    stack: " + pgImage + "\n"
	const block = "scenarios:\n  check: [accept-scenarios.sh, --tags]\n  steps: devcontainer/checks/steps.txt\n"
	withSteps := func(t *testing.T, pack, steps string) string {
		dir := recipeRealm(t, pack)
		if err := os.MkdirAll(filepath.Join(dir, "devcontainer/checks"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "devcontainer/checks/steps.txt"), []byte(steps), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	const steps = "# the generic steps\nI open the home page\nI call {string}\n"
	p, err := LoadPack(withSteps(t, recipe+stack+block, steps))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if s := p.Scenarios; s == nil || !slices.Equal(s.Check, []string{"accept-scenarios.sh", "--tags"}) || s.Steps != "devcontainer/checks/steps.txt" {
		t.Errorf("Scenarios = %+v", p.Scenarios)
	}
	if p, err := LoadPack(recipeRealm(t, recipe)); err != nil || p.Scenarios != nil {
		t.Errorf("a realm with no scenarios block: %v, %+v", err, p)
	}
	refused := map[string]struct{ pack, steps, want string }{
		"no leaf recipe": {"name: x\nversion: 0.1.0\n" + stack + block, steps,
			"scenarios belongs to a build realm that has a leaf recipe and an acceptance stack"},
		"no acceptance stack": {recipe + "sandbox:\n  stack: " + pgImage + "\n" + block, steps,
			"scenarios belongs to a build realm that has a leaf recipe and an acceptance stack"},
		"steps outside the realm": {recipe + stack + strings.Replace(block, "steps: devcontainer", "steps: ../devcontainer", 1), steps,
			"scenarios.steps \"../devcontainer/checks/steps.txt\" must be a path under devcontainer/checks/ of the realm, where the guarded checks are"},
		"steps that climb out of the checks": {recipe + stack + strings.Replace(block, "steps: devcontainer/checks/steps.txt", "steps: devcontainer/checks/../../devcontainer/checks/steps.txt", 1), steps,
			"scenarios.steps \"devcontainer/checks/../../devcontainer/checks/steps.txt\" must be a path under devcontainer/checks/ of the realm"},
		"steps the realm lacks": {recipe + stack + strings.Replace(block, "steps.txt", "patterns.txt", 1), steps,
			"scenarios.steps \"devcontainer/checks/patterns.txt\" must be a regular file of the realm, reached through no link"},
		"a pattern outside the subset": {recipe + stack + block, "I open the home page\nI choose (the) {string}\n",
			"scenarios.steps \"devcontainer/checks/steps.txt\": line 2: the step pattern I choose (the) {string}: ( ) optional text is outside the step pattern subset"},
		"a file with no pattern": {recipe + stack + block, "# nothing yet\n",
			"scenarios.steps \"devcontainer/checks/steps.txt\": the file holds no step pattern"},
		"no check":       {recipe + stack + strings.Replace(block, "  check: [accept-scenarios.sh, --tags]\n", "", 1), steps, "check"},
		"an empty check": {recipe + stack + strings.Replace(block, "[accept-scenarios.sh, --tags]", "[]", 1), steps, "check"},
		"no steps":       {recipe + stack + strings.Replace(block, "  steps: devcontainer/checks/steps.txt\n", "", 1), steps, "steps"},
		"another key":    {recipe + stack + block + "  timeout: 15m\n", steps, "timeout"},
	}
	for name, c := range refused {
		if _, err := LoadPack(withSteps(t, c.pack, c.steps)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error naming %q", name, err, c.want)
		}
	}

	// The step patterns are a check's input: a looser pattern weakens every scenario check, so the file lives under
	// devcontainer/checks/, which the guardrails guard (YG-HV-01), and is reached through no link. pack.yaml itself is not
	// guarded, so a file elsewhere in the realm is refused.
	write := func(t *testing.T, dir, f, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(f string) string {
		return recipe + stack + strings.Replace(block, "devcontainer/checks/steps.txt", f, 1)
	}
	for name, f := range map[string]string{"at the realm's root": "steps.txt", "beside the checks": "devcontainer/steps.txt", "in another folder": "checks/steps.txt"} {
		dir := recipeRealm(t, at(f))
		write(t, dir, f, steps)
		want := "scenarios.steps \"" + f + "\" must be a path under devcontainer/checks/ of the realm, where the guarded checks are"
		if _, err := LoadPack(dir); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("steps %s: LoadPack() = %v, want %q", name, err, want)
		}
	}
	const linked = "scenarios.steps \"devcontainer/checks/steps.txt\" must be a regular file of the realm, reached through no link"
	parent := recipeRealm(t, recipe+stack+block)
	outside := t.TempDir()
	write(t, outside, "checks/steps.txt", steps)
	if err := os.Symlink(outside, filepath.Join(parent, "devcontainer")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPack(parent); err == nil || !strings.HasSuffix(err.Error(), linked) {
		t.Errorf("devcontainer, a link to a folder outside the realm: LoadPack() = %v, want %q", err, linked)
	}
	last := recipeRealm(t, recipe+stack+block)
	write(t, last, "patterns.txt", steps)
	if err := os.MkdirAll(filepath.Join(last, "devcontainer/checks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(last, "patterns.txt"), filepath.Join(last, "devcontainer/checks/steps.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPack(last); err == nil || !strings.HasSuffix(err.Error(), linked) {
		t.Errorf("steps.txt, a link to a file of the realm: LoadPack() = %v, want %q", err, linked)
	}
}

// A pack's role names an adapter by its name (the registry decides which exist, not the pack schema).
func TestAPackNamesPi(t *testing.T) {
	pack := "name: x\nversion: 0.1.0\nroles:\n  implementer: { agent: pi, model: local/q }\n"
	p, err := LoadPack(recipeRealm(t, pack))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if got := p.Roles["implementer"].Agent; got != "pi" {
		t.Errorf("Agent = %q, want pi", got)
	}
}

func TestAPackRoleNameIsAPattern(t *testing.T) {
	pack := "name: x\nversion: 0.1.0\nroles:\n  implementer: { agent: Not_A_Name, model: local/q }\n"
	if _, err := LoadPack(recipeRealm(t, pack)); err == nil || !strings.Contains(err.Error(), "agent") {
		t.Errorf("LoadPack() = %v, want an error naming agent", err)
	}
}

// Where models are served, and what the operator puts in place of a graph's choice, is the operator's alone: neither a
// pack nor a graph may say it.
func TestAPackDoesNotSayWhereAModelIsServed(t *testing.T) {
	for key, value := range map[string]string{
		"endpoints": "{home: {url: \"http://127.0.0.1:8088/v1\"}}",
		"serve":     "{default: [home]}",
		"replace":   "{a/b: {r: {agent: opencode, model: m}}}",
	} {
		line := key + ": " + value + "\n"
		if _, err := LoadPack(recipeRealm(t, "name: x\nversion: 0.1.0\n"+line)); err == nil || !strings.Contains(err.Error(), "'"+key+"' not allowed") {
			t.Errorf("a pack with %s: LoadPack() = %v, want a refusal that names it", key, err)
		}
		if _, err := ParseGraph("graph.yaml", []byte(treeGraph+"\n"+line)); err == nil || !strings.Contains(err.Error(), "'"+key+"' not allowed") {
			t.Errorf("a graph with %s: ParseGraph() = %v, want a refusal that names it", key, err)
		}
		if _, err := ParseGraphPart("graph.yaml", []byte(everyKind+line)); err == nil || !strings.Contains(err.Error(), "'"+key+"' not allowed") {
			t.Errorf("a graph part with %s: ParseGraphPart() = %v, want a refusal that names it", key, err)
		}
	}
}
