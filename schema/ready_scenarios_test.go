package schema

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// boundScenarios are the scenarios of Example Studio, as Scenarios.Read returns them: S01 calls the API, and S02, a
// browser scenario, signs up through it.
var boundScenarios = []Scenario{
	{ID: "S01", Level: LevelAPI, Operations: []string{"getVersion"}},
	{ID: "S02", Level: LevelBrowser, Operations: []string{"signUp"}},
}

// scenarioPlan is boundPlan with each scenario named: S01 by the task that builds getVersion, S02 by the API task
// that builds signUp and by the web task after it, its last naming task.
func scenarioPlan() []Feature {
	fs := boundPlan()
	fs[0].Scenarios = []string{"S01"}
	fs[1].Scenarios = []string{"S02"}
	fs[2].Scenarios = []string{"S02"}
	return fs
}

func TestAPlanThatNamesEveryScenarioInTimeIsReady(t *testing.T) {
	if err := CheckReady(scenarioPlan(), boundLeaves, WithContract("repos/api", boundOps), WithScenarios("repos/web", boundScenarios)); err != nil {
		t.Fatalf("CheckReady() = %v", err)
	}
	if err := CheckReady(scenarioPlan(), boundLeaves, WithScenarios("repos/web", boundScenarios)); err != nil {
		t.Errorf("the scenarios are checked with no binding contract too: %v", err)
	}
}

func TestTheScenariosRefuseEachWrongPlan(t *testing.T) {
	cases := []struct {
		name      string
		edit      func([]Feature) []Feature
		scenarios []Scenario
		want      Problem
	}{
		{"a scenario no task names", func(fs []Feature) []Feature { fs[0].Scenarios = nil; return fs }, boundScenarios,
			Problem{"plan", "no task names the scenario S01: list it in the scenarios of the last task it needs"}},
		{"an unknown id", func(fs []Feature) []Feature { fs[0].Scenarios = []string{"S01", "S09"}; return fs }, boundScenarios,
			Problem{"s-T001", "the scenario S09 is not one of the scenarios: use one of S01, S02"}},
		{"an id one task lists twice", func(fs []Feature) []Feature { fs[0].Scenarios = []string{"S01", "S01"}; return fs }, boundScenarios,
			Problem{"s-T001", "lists the scenario S01 twice: list it once"}},
		{"a browser scenario no web task names", func(fs []Feature) []Feature { fs[2].Scenarios = nil; return fs }, boundScenarios,
			Problem{"plan", "no task of repos/web names the @browser scenario S02: list it in the scenarios of the web task that builds its screen"}},
		{"a scenario named before an operation it calls is built", func(fs []Feature) []Feature { return fs },
			[]Scenario{{ID: "S01", Level: LevelAPI, Operations: []string{"getVersion", "signUp"}}, boundScenarios[1]},
			Problem{"s-T001", "is the last task to name the scenario S01, which calls signUp, but s-T002 builds signUp after it: name S01 in s-T002 or a task after it"}},
		{"a scenario that calls an operation the contract lacks", func(fs []Feature) []Feature { return fs },
			[]Scenario{{ID: "S01", Level: LevelAPI, Operations: []string{"getVersion", "logIn"}}, boundScenarios[1]},
			Problem{"plan", "the scenario S01 calls the operation logIn, which is not in the binding contract: call one of getHealth, getVersion, signUp, or change the scenario"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs := c.edit(scenarioPlan())
			err := CheckReady(fs, boundLeaves, WithContract("repos/api", boundOps), WithScenarios("repos/web", c.scenarios))
			var re *ReadinessError
			if !errors.As(err, &re) || len(re.Problems) != 1 || re.Problems[0] != c.want {
				t.Fatalf("CheckReady() = %v; want one problem: %+v", err, c.want)
			}
			if err := CheckReady(fs, boundLeaves, WithContract("repos/api", boundOps)); err != nil {
				t.Errorf("with no scenarios, the same plan is refused: %v", err)
			}
		})
	}
}

// An operation called only in the Background counts for every scenario of the file: the reader gives each scenario
// the Background's steps first, as Gherkin compiles them.
func TestAnOperationOfTheBackgroundCountsForEachScenario(t *testing.T) {
	scenarios, err := corpusFixture(t, filepath.Join(scenariosCorpus, "ok", "background-call")).Read(corpusPatterns(t))
	if err != nil {
		t.Fatal(err)
	}
	fs := []Feature{ready("v-T001", "repos/web"), ready("v-T002", "repos/api", "v-T001")}
	fs[0].Scenarios = []string{"S02"}
	fs[1].Scenarios = []string{"S01"}
	fs[1].Operations = []string{"getVersion"}
	err = CheckReady(fs, boundLeaves, WithScenarios("repos/web", scenarios))
	var re *ReadinessError
	want := Problem{"v-T001", "is the last task to name the scenario S02, which calls getVersion, but v-T002 builds getVersion after it: name S02 in v-T002 or a task after it"}
	if !errors.As(err, &re) || !slices.Equal(re.Problems, []Problem{want}) {
		t.Fatalf("CheckReady() = %v; want %+v", err, want)
	}
}

// A plan with no scenarios given checks as before, whatever its tasks' scenarios name.
func TestWithNoScenariosATasksScenariosAreNotRead(t *testing.T) {
	fs := scenarioPlan()
	fs[0].Scenarios = []string{"S09", "S09"}
	if err := CheckReady(fs, boundLeaves, WithContract("repos/api", boundOps)); err != nil {
		t.Errorf("with no scenarios, nothing new is refused: %v", err)
	}
}

// A web leaf Odin got wrong is the run's failure, as a wrong contract leaf is.
func TestAWrongWebLeafIsNotThePlannersProblem(t *testing.T) {
	for name, leaf := range map[string]string{"no leaf": "", "a leaf that is not a project's": "repos/app"} {
		err := CheckReady(scenarioPlan(), boundLeaves, WithScenarios(leaf, boundScenarios))
		var re *ReadinessError
		if !errors.Is(err, ErrWebLeaf) || errors.As(err, &re) {
			t.Errorf("%s: CheckReady() = %v; want ErrWebLeaf and no ReadinessError", name, err)
		}
	}
}

// A ring of dependencies has no build order: the ring is the problem, and the order of the scenarios is not read.
func TestARingKeepsTheScenariosOrderUnread(t *testing.T) {
	fs := scenarioPlan()
	fs[0].DependsOn = []string{"s-T003"}
	err := CheckReady(fs, boundLeaves, WithScenarios("repos/web", boundScenarios))
	var re *ReadinessError
	if !errors.As(err, &re) || len(re.Problems) != 1 || re.Problems[0].Task != "plan" {
		t.Fatalf("CheckReady() = %v; want the ring alone", err)
	}
}

func TestAPlanTaskCarriesItsScenariosToFeaturesJSON(t *testing.T) {
	data, err := os.ReadFile("testdata/contracts/plan-ok-scenarios.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode[Plan](ContractPlan, data)
	if err != nil {
		t.Fatal(err)
	}
	fs := FeaturesFromPlan(p)
	if len(fs) != 2 || !slices.Equal(fs[0].Scenarios, []string{"S01"}) || !slices.Equal(fs[1].Scenarios, []string{"S02"}) {
		t.Fatalf("FeaturesFromPlan() = %+v; want S01 on the first task and S02 on the second", fs)
	}
	scenarios := []Scenario{
		{ID: "S01", Level: LevelAPI, Operations: []string{"getVersion"}},
		{ID: "S02", Level: LevelBrowser, Operations: []string{"getVersion"}},
	}
	if err := CheckReady(fs, []string{"repos/api", "repos/web"}, WithScenarios("repos/web", scenarios)); err != nil {
		t.Errorf("the fixture's plan is not ready with its scenarios: %v", err)
	}
}

// With no binding contract, the operations a scenario calls are not looked up: only the plan's builders are read.
func TestWithNoBindingContractAScenariosCallsAreNotLookedUp(t *testing.T) {
	scenarios := []Scenario{{ID: "S01", Level: LevelAPI, Operations: []string{"getVersion", "logIn"}}, boundScenarios[1]}
	if err := CheckReady(scenarioPlan(), boundLeaves, WithScenarios("repos/web", scenarios)); err != nil {
		t.Errorf("CheckReady() with no binding contract = %v; want nothing new refused", err)
	}
}

// Build order, not the plan's order, says which task names a scenario last: a web task listed first that depends on
// the task that builds what its scenario calls comes after it.
func TestTheLastNamingTaskIsLastInBuildOrder(t *testing.T) {
	fs := []Feature{ready("v-T001", "repos/web", "v-T002"), ready("v-T002", "repos/api")}
	fs[0].Scenarios = []string{"S01"}
	fs[1].Operations = []string{"getVersion"}
	scenarios := []Scenario{{ID: "S01", Level: LevelBrowser, Operations: []string{"getVersion"}}}
	if err := CheckReady(fs, boundLeaves, WithScenarios("repos/web", scenarios)); err != nil {
		t.Errorf("CheckReady() = %v; v-T001 comes after v-T002 in build order", err)
	}
}

// With no scenario at all, a task's scenario id says so, not an empty list of ids.
func TestATaskNamesAScenarioOfARunWithNone(t *testing.T) {
	fs := scenarioPlan()[:1]
	err := CheckReady(fs, boundLeaves, WithScenarios("repos/web", nil))
	var re *ReadinessError
	want := []Problem{{"s-T001", "the scenario S01 is not one of the scenarios: the run has no scenario, so leave the field out"}}
	if !errors.As(err, &re) || !slices.Equal(re.Problems, want) {
		t.Errorf("CheckReady() = %v; want %+v", err, want)
	}
}

// An operation a scenario calls twice outside the binding contract is one problem.
func TestAScenarioCallingAnUnknownOperationTwiceIsOneProblem(t *testing.T) {
	scenarios := []Scenario{{ID: "S01", Level: LevelAPI, Operations: []string{"getVersion", "logIn", "logIn"}}, boundScenarios[1]}
	err := CheckReady(scenarioPlan(), boundLeaves, WithContract("repos/api", boundOps), WithScenarios("repos/web", scenarios))
	var re *ReadinessError
	if !errors.As(err, &re) || len(re.Problems) != 1 {
		t.Errorf("CheckReady() = %v; want one problem", err)
	}
}
