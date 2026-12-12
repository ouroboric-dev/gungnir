package schema

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// boundOps are the operations of a binding contract of Example Studio: the template's health route, which counts as
// built, and two operations the plan must build.
var boundOps = []APIOperation{
	{ID: "getHealth", Method: "GET", Path: HealthPath},
	{ID: "getVersion", Method: "GET", Path: "/api/version"},
	{ID: "signUp", Method: "POST", Path: "/api/auth/signup"},
}

var boundLeaves = []string{"repos/api", "repos/web"}

// boundPlan is a plan that builds every operation of boundOps once, in the API leaf, and a web task after it.
func boundPlan() []Feature {
	fs := []Feature{ready("s-T001", "repos/api"), ready("s-T002", "repos/api", "s-T001"), ready("s-T003", "repos/web", "s-T002")}
	fs[0].Operations = []string{"getVersion"}
	fs[1].Operations = []string{"signUp"}
	return fs
}

func TestAPlanThatBuildsTheBindingContractOnceIsReady(t *testing.T) {
	if err := CheckReady(boundPlan(), boundLeaves, WithContract("repos/api", boundOps)); err != nil {
		t.Fatalf("CheckReady() = %v", err)
	}
	fs := boundPlan()
	fs[0].Operations = []string{"signUp", "getVersion"}
	fs[1].Operations = nil
	if err := CheckReady(fs, boundLeaves, WithContract("repos/api", boundOps)); err != nil {
		t.Errorf("one task may build several operations, in any order: %v", err)
	}
}

func TestTheBindingContractRefusesEachWrongPlan(t *testing.T) {
	cases := []struct {
		name string
		edit func([]Feature) []Feature
		task string
		want string
	}{
		{"an operation no task builds", func(fs []Feature) []Feature { fs[1].Operations = nil; return fs },
			"plan", "no task builds the operation signUp (POST /api/auth/signup) of the binding contract"},
		{"an operation two tasks build", func(fs []Feature) []Feature { fs[1].Operations = []string{"signUp", "getVersion"}; return fs },
			"s-T002", "the operation getVersion is built by s-T001 too: one task builds each operation"},
		{"an operation one task lists twice", func(fs []Feature) []Feature { fs[1].Operations = []string{"signUp", "signUp"}; return fs },
			"s-T002", "lists the operation signUp twice"},
		{"an id the contract lacks", func(fs []Feature) []Feature { fs[1].Operations = []string{"signUp", "logIn"}; return fs },
			"s-T002", "the operation logIn is not in the binding contract (getHealth, getVersion, signUp)"},
		{"operations outside the leaf that owns the contract", func(fs []Feature) []Feature { fs[2].Operations = []string{"getVersion"}; return fs },
			"s-T003", "lists operations, but its layer repos/web does not own the binding contract: only a task of repos/api builds operations"},
		{"the health route, which the template builds", func(fs []Feature) []Feature { fs[0].Operations = []string{"getVersion", "getHealth"}; return fs },
			"s-T001", "the operation getHealth is the template's health route (GET /api/healthz), which the leaf already has: leave it out"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs := c.edit(boundPlan())
			err := CheckReady(fs, boundLeaves, WithContract("repos/api", boundOps))
			var re *ReadinessError
			if !errors.As(err, &re) || len(re.Problems) != 1 || re.Problems[0].Task != c.task || re.Problems[0].Text != c.want {
				t.Fatalf("CheckReady() = %v; want one problem of %s: %q", err, c.task, c.want)
			}
			if err := CheckReady(fs, boundLeaves); err != nil {
				t.Errorf("with no binding contract, the same plan is refused: %v", err)
			}
		})
	}
}

func TestTheBindingContractListsEveryProblem(t *testing.T) {
	fs := boundPlan()
	fs[0].Operations = []string{"logIn"}
	fs[2].Operations = []string{"signUp"}
	err := CheckReady(fs, boundLeaves, WithContract("repos/api", boundOps))
	var re *ReadinessError
	if !errors.As(err, &re) {
		t.Fatalf("CheckReady() = %v", err)
	}
	var tasks []string
	for _, p := range re.Problems {
		tasks = append(tasks, p.Task)
	}
	if want := []string{"s-T001", "s-T003", "plan"}; !slices.Equal(tasks, want) {
		t.Errorf("problems = %+v; want one of each task in the plan's order, then getVersion that no task builds", re.Problems)
	}
}

// A plan with no binding contract checks as before, with operations or without, whatever they name.
func TestWithNoBindingContractOperationsAreNotRead(t *testing.T) {
	fs := boundPlan()
	if err := CheckReady(fs, boundLeaves); err != nil {
		t.Errorf("a plan with operations and no binding contract: %v", err)
	}
	for i := range fs {
		fs[i].Operations = nil
	}
	if err := CheckReady(fs, boundLeaves); err != nil {
		t.Errorf("a plan with no operations and no binding contract: %v", err)
	}
	fs = boundPlan()
	fs[0].Operations, fs[2].Operations = []string{"logIn", "logIn", "getHealth"}, []string{"signUp"}
	if err := CheckReady(fs, boundLeaves); err != nil {
		t.Errorf("with no binding contract, nothing new is refused: %v", err)
	}
}

func TestAPlanTaskCarriesItsOperationsToFeaturesJSON(t *testing.T) {
	data, err := os.ReadFile("testdata/contracts/plan-ok-operations.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode[Plan](ContractPlan, data)
	if err != nil {
		t.Fatal(err)
	}
	fs := FeaturesFromPlan(p)
	if len(fs) != 2 || !slices.Equal(fs[0].Operations, []string{"getVersion"}) || fs[1].Operations != nil {
		t.Fatalf("FeaturesFromPlan() = %+v; want getVersion on the first task and none on the second", fs)
	}
	ops := []APIOperation{{ID: "getHealth", Method: "GET", Path: HealthPath}, {ID: "getVersion", Method: "GET", Path: "/api/version"}}
	if err := CheckReady(fs, []string{"repos/api", "repos/web"}, WithContract("repos/api", ops)); err != nil {
		t.Errorf("the fixture's plan is not ready with the content smoke's contract: %v", err)
	}

	path := filepath.Join(t.TempDir(), "features.json")
	file := Features{Run: "r", Source: "plan.json", SourceSHA256: strings.Repeat("a", 64)}
	for _, f := range fs {
		file.Tasks = append(file.Tasks, FeatureRecord{Feature: f, Status: TaskTodo})
	}
	if err := file.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFeatures(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Tasks[0].Operations, []string{"getVersion"}) {
		t.Errorf("features.json lost the operations: %+v", got.Tasks[0])
	}
	saved, _ := os.ReadFile(path)
	var raw struct{ Tasks []map[string]any }
	if err := json.Unmarshal(saved, &raw); err != nil {
		t.Fatal(err)
	}
	if _, has := raw.Tasks[1]["operations"]; has {
		t.Error("a task with no operations writes an empty list")
	}
}
