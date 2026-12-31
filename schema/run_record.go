package schema

// StepChoice is what runs one step of a graph, or one reviewer, and where: an item of steps in the run view, in the run
// record and in a pack of the graph store. Its key is the step's name, a node's id or Node.SessionKey for a reviewer.
// The run record is Odin's type (metrics.Run), which holds them as
//
//	Steps map[string]schema.StepChoice `json:"steps,omitempty"`
//
// Endpoint, EndpointModel and Paid are the place, all three or none: a scripted step has none, and so has a step for
// which nobody chose a place yet.
type StepChoice struct {
	Agent         string `json:"agent"`
	Model         string `json:"model"`            // the model's common name
	Effort        string `json:"effort,omitempty"` // low, medium, high or off; none is sent when it is absent
	Endpoint      string `json:"endpoint,omitempty"`
	EndpointModel string `json:"endpoint_model,omitempty"` // the endpoint's own name for the model
	Paid          *bool  `json:"paid,omitempty"`           // a pointer, so an unpaid step is still written
}

// ScenarioNotRun is one item of the run record's scenarios_not_run (ygg.run-record/v1, change
// binding-contract-and-scenarios): a scenario of the run that had not run when the record was built, and why. The
// record itself is Odin's type (metrics.Run), which holds the list as
//
//	ScenariosNotRun *[]schema.ScenarioNotRun `json:"scenarios_not_run,omitempty"`
//
// A nil pointer is no field, for a graph with no scenarios node; a pointer to an empty list is [], for a run in
// which no scenario is waiting or given up. The pointer keeps the two apart where a nil and an empty slice would not
// show it. The list is final only once the run's status is done. Its items follow the plan: the scenarios in the order
// their ids first appear in it.
type ScenarioNotRun struct {
	ID     string               `json:"id"`     // the scenario's id, S01, as its tag @S01 names it
	Reason ScenarioNotRunReason `json:"reason"` // why it had not run
	Task   string               `json:"task"`   // given-up: the first given up in plan order; not-reached: the last naming task
}

// ScenarioNotRunReason is why a scenario had not run when the record was built.
type ScenarioNotRunReason string

const (
	// ScenarioGivenUp: a task that names the scenario was given up, so the scenario must not run. It wins over
	// ScenarioNotReached.
	ScenarioGivenUp ScenarioNotRunReason = "given-up"
	// ScenarioNotReached: the loop of the scenario's last naming task had not run when the record was built.
	ScenarioNotReached ScenarioNotRunReason = "not-reached"
)
