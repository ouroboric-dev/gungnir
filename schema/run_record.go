package schema

// ScenarioNotRun is one item of the run record's scenarios_not_run (ygg.run-record/v1, change
// binding-contract-and-scenarios): a scenario of the run that never ran, and why. The record itself is Odin's type
// (metrics.Run), which holds the list as
//
//	ScenariosNotRun *[]schema.ScenarioNotRun `json:"scenarios_not_run,omitempty"`
//
// A nil pointer is no field, for a graph with no scenarios node; a pointer to an empty list is [], for a run in
// which every scenario ran. The pointer keeps the two apart where a nil and an empty slice would not show it.
type ScenarioNotRun struct {
	ID     string               `json:"id"`     // the scenario's id, S01, as its tag @S01 names it
	Reason ScenarioNotRunReason `json:"reason"` // why it never ran
	Task   string               `json:"task"`   // given-up: the task that was given up; not-reached: the naming task whose loop never ran
}

// ScenarioNotRunReason is why a scenario never ran.
type ScenarioNotRunReason string

const (
	// ScenarioGivenUp: a task that names the scenario was given up, so the scenario must not run.
	ScenarioGivenUp ScenarioNotRunReason = "given-up"
	// ScenarioNotReached: the run ended before the loop of the scenario's last naming task ran, for example a run
	// stopped or abandoned.
	ScenarioNotReached ScenarioNotRunReason = "not-reached"
)
