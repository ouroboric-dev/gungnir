package trackertest

import (
	"context"
	"errors"
	"time"

	"github.com/ouroboric-dev/gungnir"
)

// TokenEnv is the environment variable that holds the tracker credential for the adapter.
const TokenEnv = gungnir.TrackerTokenEnv

// ErrUnsupported is what Inspect, Fault, Cleanup and Label of a Setup return when the tracker cannot do it.
var ErrUnsupported = errors.New("unsupported")

// Config says which adapter program to test and how.
type Config struct {
	Program string        // the adapter program to run
	Args    []string      // its arguments
	Env     []string      // its environment as KEY=value entries; the process environment is never passed on
	Setup   Setup         // seeds and inspects the tracker
	Timeout time.Duration // the limit of one request; 0, negative or above 60s gives 60s
}

// Setup seeds a tracker and looks into it. Inspect, Fault and Cleanup may return ErrUnsupported (checked with
// errors.Is); Seed may not.
//
// When SeedRequest.ManyPages is true the setup adds items in the state of the first item asked for until a list
// of that state needs at least three pages. A fault holds until Cleanup. After an item is deleted, Inspect of its
// key returns an error that is not ErrUnsupported.
//
// Seed has to manage every one of the six stages (triage, ready, active, review, done and dropped), because the
// describe case seeds one item of each, and the suite sends every state word Seed returned, each once, as
// mapped_states on every request. This asks it of the suite's setup only: a real project may leave a stage out
// of its map.
type Setup interface {
	Seed(ctx context.Context, req SeedRequest) (Seeded, error)
	Inspect(ctx context.Context, key string) (Inspection, error)
	Fault(ctx context.Context, kind FaultKind) (FaultPlan, error)
	Cleanup(ctx context.Context) error
}

// LabelSetup is a Setup that can also put a word on an item that is not a state. A Setup may implement it; the case
// unmapped-label is skipped when it does not.
type LabelSetup interface {
	// Label puts word on the item key as a label (or the tracker's like word) that is not a state, until Cleanup.
	// It may return ErrUnsupported.
	Label(ctx context.Context, key string, word string) error
}

// SettingsSetup is a Setup whose adapter takes settings. A Setup may implement it; the case settings-refused is
// skipped when it does not.
type SettingsSetup interface {
	// BadSettings returns settings that the adapter must refuse, at least one. It may return ErrUnsupported.
	BadSettings(ctx context.Context) (map[string]string, error)
}

// SeedRequest asks a Setup for items.
type SeedRequest struct {
	Items     []SeedItem
	ManyPages bool
}

// SeedItem is one item to seed.
type SeedItem struct {
	Title string
	Body  string
	Stage gungnir.TrackerStage
}

// Seeded is what a Setup made.
type Seeded struct {
	Keys    []string // first those asked for, in order, then the ones ManyPages added
	States  []string // the state of each key, in the order of Keys
	Missing string   // a key that does not exist
	Target  *gungnir.TrackerTarget
	Token   string
}

// Inspection is what a tracker holds of one item.
type Inspection struct {
	State    string
	Comments []string // oldest first
	Title    string
	Body     string
}

// FaultKind names a fault a Setup can make the tracker show.
type FaultKind string

const (
	FaultRateLimited       FaultKind = "rate_limited"
	FaultCredentialRefused FaultKind = "credential_refused" //nolint:gosec // a fault name, not a credential
	FaultWriteRefused      FaultKind = "write_refused"
	FaultUnreachable       FaultKind = "unreachable"
	// FaultTransitionRefused makes the tracker refuse, by a rule of its own, every change of state of the seeded
	// items until Cleanup.
	FaultTransitionRefused FaultKind = "transition_refused"
	// FaultNotSent makes a change stay in the adapter's copy and not reach the tracker, until Cleanup.
	FaultNotSent FaultKind = "not_sent"
	// FaultStale makes the adapter unable to bring its copy up to date for a read, until Cleanup.
	FaultStale FaultKind = "stale"
)

// FaultPlan says what to change in a request to meet a fault: a nil Target keeps the seeded target, an empty
// Token keeps the seeded token.
type FaultPlan struct {
	Target *gungnir.TrackerTarget
	Token  string
}

// Status is the outcome of a case.
type Status string

const (
	Passed  Status = "passed"
	Failed  Status = "failed"
	Skipped Status = "skipped"
)

// CaseResult is the outcome of one case.
type CaseResult struct {
	Name   string
	Status Status
	Reason string
}

// Report holds the outcome of every case, in order.
type Report struct {
	Cases []CaseResult
}

// Failed returns the failed cases in order.
func (r Report) Failed() []CaseResult {
	var out []CaseResult
	for _, c := range r.Cases {
		if c.Status == Failed {
			out = append(out, c)
		}
	}
	return out
}
