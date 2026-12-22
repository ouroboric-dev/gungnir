package gungnir

import (
	"errors"
	"fmt"
	"slices"
	"sort"
)

// ErrTrackerUnknownState is wrapped by Apply when no stage lists the item's state.
var ErrTrackerUnknownState = errors.New("the stage map does not name the state")

// TrackerStages maps each stage to the tracker's state words that belong to it.
// A stage may be left out. The first state listed is the one a move to that stage sets.
type TrackerStages map[TrackerStage][]string

// Check refuses an unknown stage, a stage with no states, an empty state, and a state listed twice.
func (m TrackerStages) Check() error {
	all := AllTrackerStages()
	var unknown []string
	for s := range m {
		if !slices.Contains(all, s) {
			unknown = append(unknown, string(s))
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("the stage map lists %q, which is not a stage", unknown[0])
	}
	owner := map[string]TrackerStage{}
	for _, s := range all {
		states, ok := m[s]
		if !ok {
			continue
		}
		if len(states) == 0 {
			return fmt.Errorf("the stage %s lists no states", s)
		}
		for _, st := range states {
			if st == "" {
				return fmt.Errorf("the stage %s lists an empty state", s)
			}
			if prev, dup := owner[st]; dup {
				if prev == s {
					return fmt.Errorf("the state %q is listed twice under %s", st, s)
				}
				return fmt.Errorf("the state %q is listed under both %s and %s", st, prev, s)
			}
			owner[st] = s
		}
	}
	return nil
}

// State returns the first state listed for the stage.
func (m TrackerStages) State(stage TrackerStage) (string, error) {
	if !slices.Contains(AllTrackerStages(), stage) {
		return "", fmt.Errorf("%q is not a stage", string(stage))
	}
	states := m[stage]
	if len(states) == 0 {
		return "", fmt.Errorf("the stage map lists no state for the stage %s", stage)
	}
	return states[0], nil
}

// Apply returns the item with the stage that lists its state, matched exactly.
func (m TrackerStages) Apply(w TrackerWireItem) (TrackerItem, error) {
	for _, s := range AllTrackerStages() {
		if slices.Contains(m[s], w.State) {
			return TrackerItem{TrackerWireItem: w, Stage: s}, nil
		}
	}
	return TrackerItem{}, fmt.Errorf("the item %s is in the state %q: %w", w.Ref, w.State, ErrTrackerUnknownState)
}
