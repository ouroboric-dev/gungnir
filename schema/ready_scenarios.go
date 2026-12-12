package schema

import (
	"errors"
	"fmt"
	"slices"
)

// WithScenarios gives readiness the run's scenarios (change binding-contract-and-scenarios), as Scenarios.Read returns
// them, and webLeaf, the path in the project of the web leaf, as a task's layer names it. The plan must then name each
// scenario in a task, name only those, have a task of webLeaf name each @browser scenario, and, in build order
// (ReadyOrder), never put the last task that names a scenario before a task that builds an operation it calls: the
// scenario runs from that task's loop on. A task builds the operations it lists (Operations), with a binding contract or
// without. With WithContract too, a scenario may call only the binding contract's operations. A web leaf that is
// empty, or not one of CheckReady's leaves when they are given, is the run's mistake: CheckReady then fails with
// ErrWebLeaf and no *ReadinessError. With no scenarios given, a task's scenarios are not read.
func WithScenarios(webLeaf string, scenarios []Scenario) ReadyOption {
	return func(r *readyRun) { r.scenarios = &runScenarios{webLeaf: webLeaf, scenarios: scenarios} }
}

// ErrWebLeaf is CheckReady's error when the web leaf of the scenarios is empty or not a leaf of the project: the run's
// own failure, never the planner's.
var ErrWebLeaf = errors.New("the web leaf of the scenarios is wrong")

// runScenarios are the run's scenarios as readiness reads them.
type runScenarios struct {
	webLeaf   string
	scenarios []Scenario
}

// problems refuses, of the tasks' scenarios: an id a task lists twice and one that is not a scenario; and, of the
// scenarios: one no task names, a @browser one no web task names, and one whose last naming task comes before a task
// that builds an operation it calls; given the binding contract, one that calls an operation the contract lacks. With
// a ring of dependencies there is no build order, and the last is not read.
func (b *runScenarios) problems(fs []Feature, contract *boundContract) []Problem {
	var ps []Problem
	var ids []string
	for _, s := range b.scenarios {
		ids = append(ids, s.ID)
	}
	namers := map[string][]Feature{}
	for _, f := range fs {
		listed := map[string]int{}
		for _, id := range f.Scenarios {
			switch listed[id]++; {
			case listed[id] == 2:
				ps = append(ps, Problem{f.ID, fmt.Sprintf("lists the scenario %s twice: list it once", id)})
			case listed[id] > 2:
			case len(ids) == 0:
				ps = append(ps, Problem{f.ID, fmt.Sprintf("the scenario %s is not one of the scenarios: the run has no scenario, so leave the field out", id)})
			case !slices.Contains(ids, id):
				ps = append(ps, Problem{f.ID, fmt.Sprintf("the scenario %s is not one of the scenarios: use one of %s", id, listIDs(ids))})
			default:
				namers[id] = append(namers[id], f)
			}
		}
	}
	pos := map[string]int{} // a task's place in build order, from 1
	if order, err := ReadyOrder(fs); err == nil {
		for i, f := range order {
			pos[f.ID] = i + 1
		}
	}
	builder := map[string]string{}
	for _, f := range fs {
		for _, op := range f.Operations {
			if builder[op] == "" {
				builder[op] = f.ID
			}
		}
	}
	var contractIDs []string
	if contract != nil {
		for _, o := range contract.ops {
			contractIDs = append(contractIDs, o.ID)
		}
	}
	for _, s := range b.scenarios {
		for i, op := range s.Operations {
			if contract != nil && !slices.Contains(contractIDs, op) && !slices.Contains(s.Operations[:i], op) {
				ps = append(ps, Problem{"plan", fmt.Sprintf("the scenario %s calls the operation %s, which is not in the binding contract: call one of %s, or change the scenario",
					s.ID, op, listIDs(contractIDs))})
			}
		}
		ns := namers[s.ID]
		if len(ns) == 0 {
			ps = append(ps, Problem{"plan", fmt.Sprintf("no task names the scenario %s: list it in the scenarios of the last task it needs", s.ID)})
			continue
		}
		if s.Level == LevelBrowser && !slices.ContainsFunc(ns, func(f Feature) bool { return f.Layer == b.webLeaf }) {
			ps = append(ps, Problem{"plan", fmt.Sprintf("no task of %s names the @browser scenario %s: list it in the scenarios of the web task that builds its screen", b.webLeaf, s.ID)})
		}
		last := slices.MaxFunc(ns, func(x, y Feature) int { return pos[x.ID] - pos[y.ID] })
		for _, op := range s.Operations {
			if by := builder[op]; by != "" && pos[by] > pos[last.ID] {
				ps = append(ps, Problem{last.ID, fmt.Sprintf("is the last task to name the scenario %s, which calls %s, but %s builds %s after it: name %s in %s or a task after it",
					s.ID, op, by, op, s.ID, by)})
			}
		}
	}
	return ps
}
