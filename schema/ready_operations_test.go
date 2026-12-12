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
			"plan", "no task builds the operation signUp (POST /api/auth/signup) of the binding contract: list it in the operations of one task of repos/api"},
		{"an operation two tasks build", func(fs []Feature) []Feature { fs[1].Operations = []string{"signUp", "getVersion"}; return fs },
			"s-T002", "the operation getVersion is built by s-T001 too: one task builds each operation, so list it once"},
		{"an operation one task lists twice", func(fs []Feature) []Feature { fs[1].Operations = []string{"signUp", "signUp"}; return fs },
			"s-T002", "lists the operation signUp twice: list it once"},
		{"an operation one task lists three times", func(fs []Feature) []Feature { fs[1].Operations = []string{"signUp", "signUp", "signUp"}; return fs },
			"s-T002", "lists the operation signUp twice: list it once"},
		{"an id the contract lacks", func(fs []Feature) []Feature { fs[1].Operations = []string{"signUp", "logIn"}; return fs },
			"s-T002", "the operation logIn is not in the binding contract: use one of getVersion, signUp"},
		{"operations outside the leaf that owns the contract", func(fs []Feature) []Feature { fs[2].Operations = []string{"getVersion"}; return fs },
			"s-T003", "lists operations getVersion, but its layer repos/web does not own the binding contract: move them to a task of repos/api, or leave the field out"},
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

// A task outside the owning leaf is refused once, naming its ids, and an id only it lists is built by no task.
func TestATaskOutsideTheLeafBuildsNothing(t *testing.T) {
	fs := boundPlan()
	fs[1].Operations = nil
	fs[2].Operations = []string{"signUp", "getVersion"}
	err := CheckReady(fs, boundLeaves, WithContract("repos/api", boundOps))
	var re *ReadinessError
	if !errors.As(err, &re) {
		t.Fatalf("CheckReady() = %v", err)
	}
	want := []Problem{
		{"s-T003", "lists operations signUp, getVersion, but its layer repos/web does not own the binding contract: move them to a task of repos/api, or leave the field out"},
		{"plan", "no task builds the operation signUp (POST /api/auth/signup) of the binding contract: list it in the operations of one task of repos/api"},
	}
	if !slices.Equal(re.Problems, want) {
		t.Errorf("problems = %+v; want %+v", re.Problems, want)
	}
}

// A leaf Odin got wrong is Odin's failure, never the planner's: it is a plain error, and no task is blamed.
func TestAWrongContractLeafIsNotThePlannersProblem(t *testing.T) {
	for name, c := range map[string]struct {
		leaf   string
		leaves []string
	}{
		"no leaf":                        {"", boundLeaves},
		"no leaf and no leaf list":       {"", nil},
		"a leaf that is not a project's": {"repos/server", boundLeaves},
	} {
		err := CheckReady(boundPlan(), c.leaves, WithContract(c.leaf, boundOps))
		var re *ReadinessError
		if !errors.Is(err, ErrContractLeaf) || errors.As(err, &re) {
			t.Errorf("%s: CheckReady() = %v; want ErrContractLeaf and no ReadinessError", name, err)
		}
	}
	if err := CheckReady(boundPlan(), nil, WithContract("repos/api", boundOps)); err != nil {
		t.Errorf("with no leaf list, the contract's leaf is not looked up: %v", err)
	}
}

// nil leaves are not looked up, but an empty list is Odin's word for a project with no leaf (planLeaves): no leaf is
// valid, so the contract's leaf is the run's mistake, and every task's layer is refused. Treating an empty list as no
// list would let any layer through.
func TestAnEmptyLeafListHoldsNoLeaf(t *testing.T) {
	err := CheckReady(boundPlan(), []string{}, WithContract("repos/api", boundOps))
	var re *ReadinessError
	if !errors.Is(err, ErrContractLeaf) || errors.As(err, &re) {
		t.Errorf("CheckReady() with an empty leaf list = %v; want ErrContractLeaf and no ReadinessError", err)
	}
	fs := boundPlan()
	err = CheckReady(fs, []string{})
	if !errors.As(err, &re) || len(re.Problems) != len(fs) {
		t.Fatalf("CheckReady() with an empty leaf list and no contract = %v; want one problem for each task", err)
	}
	for i, p := range re.Problems {
		if p.Task != fs[i].ID || !strings.Contains(p.Text, "is not a leaf of this project") {
			t.Errorf("problem %d = %+v; want the layer of %s refused", i, p, fs[i].ID)
		}
	}
}

// The plan's schema lets a task list any operationId that a contract may hold.
func TestAPlanListsAnOperationIdOfTheMost(t *testing.T) {
	data, err := os.ReadFile("plan.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs struct {
			Task struct {
				Properties struct {
					Operations struct {
						Items struct {
							MaxLength int `json:"maxLength"`
						} `json:"items"`
					} `json:"operations"`
				} `json:"properties"`
			} `json:"task"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	if got := s.Defs.Task.Properties.Operations.Items.MaxLength; got != MaxOperationID {
		t.Errorf("an operations entry holds at most %d characters; want MaxOperationID, %d", got, MaxOperationID)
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
