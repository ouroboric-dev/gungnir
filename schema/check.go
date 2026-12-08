package schema

import "fmt"

// CheckResult is what one check of the ladder wrote (ygg.check/v1). It is not an agent's output: factory code
// writes it from the tool's machine output. Passed is true only when Failures is empty. PassedTests lists the
// tests the tool saw pass, where it reports them; a test in neither list may not have run.
type CheckResult struct {
	Check       string         `json:"check"`
	Passed      bool           `json:"passed"`
	ExitCode    int            `json:"exit_code"`
	TimedOut    bool           `json:"timed_out"`
	DurationMS  int64          `json:"duration_ms"`
	Counts      *Counts        `json:"counts,omitempty"` // where the tool has them
	Failures    []CheckFailure `json:"failures,omitzero"`
	PassedTests []string       `json:"passed_tests,omitzero"` // the ids of the tests that ran and passed, as failures[].test has them
	Notes       []string       `json:"notes,omitzero"`
}

// Verify refuses a test listed both as passed and as failed. Decode calls it as it calls Check on other types;
// the field named Check leaves no room for a method of that name.
func (r *CheckResult) Verify() error {
	passed := make(map[string]bool, len(r.PassedTests))
	for _, id := range r.PassedTests {
		passed[id] = true
	}
	for _, f := range r.Failures {
		if f.Test != "" && passed[f.Test] {
			return fmt.Errorf("test %s is listed as passed and as failed", f.Test)
		}
	}
	return nil
}

// Counts are the tool's own totals.
type Counts struct {
	Run     int `json:"run"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// FailureService is the kind of a failure that is not the work's: a service that the sandbox gives the check (a
// database, a store) did not answer (spec §9.5). The other kinds have no constant: no code tells them apart.
const FailureService = "service"

// ServiceUnavailable reports whether the check failed only because a service did not answer: it did not pass, it
// lists at least one failure, and every failure is of the kind service. Such a check judged nothing: it raises no
// finding and uses no attempt, and Odin runs it once more (spec §9.5, §7.3).
func (r *CheckResult) ServiceUnavailable() bool {
	if r.Passed || len(r.Failures) == 0 {
		return false
	}
	for _, f := range r.Failures {
		if f.Kind != FailureService {
			return false
		}
	}
	return true
}

// CheckFailure is one thing a check found wrong. Kind is one of test, lint, type, build, scan, policy, service or
// other: a fact about the tool, not a judgement. service is a service of the sandbox that did not answer.
type CheckFailure struct {
	Kind     string `json:"kind"`
	Test     string `json:"test,omitempty"`     // the test's id, where there is one
	Location string `json:"location,omitempty"` // file:line or file:line:column, where the tool gives one
	Message  string `json:"message"`
}
