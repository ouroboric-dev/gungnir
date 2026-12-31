// Package gungnir is the contract every Yggdrasil component implements (spec §2.2).
package gungnir

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"strings"
	"time"
)

// Agent runs one agent session. The adapters live in Gleipnir.
type Agent interface {
	Name() string
	Run(ctx context.Context, t Task) (Result, error)
}

// Submitter is the optional interface of an adapter that hands a session's typed output back through the
// ygg-submit tool, so Result.Submitted holds it. An adapter that does not implement it submits nothing.
type Submitter interface {
	Submits() bool
}

// ImageReader is the interface of an adapter that says whether its model reads images. An adapter that does not
// implement it reads none. A task with Images goes to an adapter that reads them, or the session fails before it
// starts (change reviewer-screenshots, delta §5).
type ImageReader interface {
	ReadsImages() bool
}

// Blocked says a session could not do its work, and why. Every agent output may hold one.
type Blocked struct {
	Reason string `json:"reason"`
	// Contract says the implementer finds the binding contract wrong (change binding-contract-and-scenarios): the
	// escalation is contract-disputed. Only the implementer's answer (ygg.implement/v1) may set it.
	Contract bool `json:"contract,omitempty"`
}

// Task is one agent session's input. Every session starts clean (spec §4.4).
type Task struct {
	Role          string        // the factory.yaml role, such as "planner"
	Node          string        // the graph node that runs the session
	Attempt       int           // 1 the first time the node runs; one more on every re-run
	Prompt        string        // the full prompt
	Workdir       string        // the only directory the session may change
	Model         string        // the endpoint's own name for the model; the role's model for an adapter that needs no place
	ReadOnly      bool          // read-only roles get read and search tools only
	MaxTurns      int           // 0: the adapter's own limit
	MaxTokens     int           // 0: no limit
	Timeout       time.Duration // 0: no limit beyond the context
	EnvAllowlist  []string      // the host variables the session may see
	TranscriptDir string        // where the adapter writes the session's transcript
	Output        string        // the contract id the session returns, such as "ygg.plan/v1"; empty for none
	Images        []string      // PNG files in Workdir, as relative paths with no ".."; an adapter puts them in the first message, in order
	Sandbox       Runner        // runs the session's commands in the leaf's sandbox; nil when the adapter works on the host
	// Gateway is how the session reaches its endpoint through the gateway; nil only for an adapter that needs no place.
	Gateway *SessionGateway
}

// SessionGateway is how one session reaches its provider through the gateway: the gateway's address and the
// random value the session holds in place of the token.
type SessionGateway struct{ URL, Placeholder string }

// String and GoString hide the address and the placeholder, so that a printed task or an error that wraps one
// holds neither.
func (SessionGateway) String() string   { return "gateway [hidden]" }
func (SessionGateway) GoString() string { return "gungnir.SessionGateway{[hidden]}" }

// CheckImages refuses an image that is not a PNG file inside the session's working folder: an absolute path, a
// path that leaves the folder, a name that is not .png or a repeated path. An adapter calls it before it starts.
func (t Task) CheckImages() error {
	seen := map[string]bool{}
	for _, p := range t.Images {
		switch {
		case p == "" || strings.ContainsRune(p, '\\') || strings.ContainsRune(p, 0):
			return fmt.Errorf("image %q is not a relative path", p)
		case path.IsAbs(p) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../"):
			return fmt.Errorf("image %q is not a clean path inside the working folder", p)
		case !strings.HasSuffix(p, ".png") || strings.HasSuffix(p, "/"):
			return fmt.Errorf("image %q is not a PNG file", p)
		case seen[p]:
			return fmt.Errorf("image %q is listed twice", p)
		}
		seen[p] = true
	}
	return nil
}

// Status is how a session ended.
type Status string

const (
	StatusOK     Status = "ok"
	StatusFailed Status = "failed"
)

// Usage is what a session consumed. Tokens and turns are the primary numbers (spec §5).
type Usage struct {
	InTok    int64 `json:"in_tok"`
	OutTok   int64 `json:"out_tok"`
	CacheTok int64 `json:"cache_tok"`
	Turns    int64 `json:"turns"`
	// Compactions is how many times the harness compacted the session's context. Zero when the adapter does not
	// report it. A compaction's step is not a turn of the work. It is a measurement, never a limit.
	Compactions   int64   `json:"compactions,omitempty"`
	CostUSD       float64 `json:"cost_usd"` // 0 from an adapter that knows no cost of its own
	CostEstimated bool    `json:"cost_estimated"`
	// BilledUSD is the part of CostUSD that a paid endpoint bills (schema.Endpoint.Paid). A subscription's
	// sessions have a cost figure, what they would cost on the API, and bill nothing. The dollar caps count this.
	BilledUSD float64 `json:"billed_usd,omitempty"`
	// BilledEstimated marks BilledUSD as CostEstimated marks CostUSD: what a provider reported is no estimate because of
	// a cost beside it that nobody billed. Odin keeps it out of the spend journal, which an older ygg reads strictly.
	BilledEstimated bool `json:"billed_estimated,omitempty"`
	// CostFromGateway says that CostUSD was made from what the gateway reported, in place of the figure of the
	// session's program. The engine sets it, never an adapter.
	CostFromGateway bool `json:"cost_from_gateway,omitempty"`
}

// Add returns the sum of u and v. The sum is estimated if either part is, and so is its billed part. Its cost came from the gateway if that of
// each part did; a part with neither a cost nor tokens does not count.
func (u Usage) Add(v Usage) Usage {
	return Usage{
		InTok:           u.InTok + v.InTok,
		OutTok:          u.OutTok + v.OutTok,
		CacheTok:        u.CacheTok + v.CacheTok,
		Turns:           u.Turns + v.Turns,
		Compactions:     u.Compactions + v.Compactions,
		CostUSD:         u.CostUSD + v.CostUSD,
		CostEstimated:   u.CostEstimated || v.CostEstimated,
		BilledUSD:       u.BilledUSD + v.BilledUSD,
		BilledEstimated: u.BilledEstimated || v.BilledEstimated,
		CostFromGateway: (u.CostFromGateway || v.CostFromGateway) &&
			(u.CostFromGateway || u.free()) && (v.CostFromGateway || v.free()),
	}
}

// free reports whether u has neither a cost nor tokens, whose cost would be unknown.
func (u Usage) free() bool { return u.CostUSD == 0 && u.InTok == 0 && u.OutTok == 0 && u.CacheTok == 0 }

// FailureKind says how a session failed, which decides what happens next (spec §12).
type FailureKind string

const (
	// FailureAgent is the default: a non-zero exit, a timeout or output that can't be
	// read. It counts as a loop attempt.
	FailureAgent FailureKind = "agent"
	// FailureTransient is an HTTP 429 or 5xx, a network error or a CLI that crashed at start. It is
	// retried with backoff, and is not a loop attempt.
	FailureTransient FailureKind = "transient"
	// FailureQuota is a provider quota or credit that is used up. The run pauses until it is back.
	FailureQuota FailureKind = "quota"
	// FailureInfra is the sandbox or the engine failing under a session. The run stops, with no retry loop.
	FailureInfra FailureKind = "infra"
	// FailureTokenLimit is a session stopped for passing its node's max_tokens. It counts as a loop attempt,
	// and is never a hard stop.
	FailureTokenLimit FailureKind = "token-limit"
	// FailureTurnLimit is a session that reached its node's max_turns without handing back its output (no valid
	// submit). Odin asks once more, with the session's notes. It counts against the run's caps.
	FailureTurnLimit FailureKind = "turn-limit"
)

// MaxOutput is the most bytes of a session's final answer a Result holds. A longer answer is an
// agent failure, never a truncated pass.
const MaxOutput = 256 << 10

// Result is how a session ended and what it cost.
type Result struct {
	Status         Status
	Summary        string
	Usage          Usage
	TranscriptPath string
	CLIVersion     string      // the agent tool's version; may be empty
	Failure        FailureKind // a failed result: how it failed; empty means FailureAgent
	Output         string      // the session's final answer, whole, up to MaxOutput bytes; a reviewer's findings come in it
	// Submitted is the output document of the last accepted submit; nil for none. When that call named a draft
	// file, the adapter reads the file from the workspace and this holds its document.
	Submitted []byte
}

// SessionError is a session that ended without a usable Result. Usage is what could be read of the
// session before it ended: a lower bound, so the caps count at least that much. A plain error from an
// adapter is an agent failure.
type SessionError struct {
	Kind  FailureKind
	Err   error
	Usage Usage
}

func (e *SessionError) Error() string { return e.Err.Error() }
func (e *SessionError) Unwrap() error { return e.Err }

// FailureOf returns how err failed a session: the kind of the first *SessionError in its chain, or
// FailureAgent for any other error.
func FailureOf(err error) FailureKind {
	var se *SessionError
	if errors.As(err, &se) && se.Kind != "" {
		return se.Kind
	}
	return FailureAgent
}

// Validate refuses a result that could be misread as a pass. Missing or malformed data is never
// defaulted (spec §4.6).
func (r Result) Validate() error {
	if r.Status != StatusOK && r.Status != StatusFailed {
		return fmt.Errorf("result status %q is neither %q nor %q", r.Status, StatusOK, StatusFailed)
	}
	u := r.Usage
	if u.InTok < 0 || u.OutTok < 0 || u.CacheTok < 0 || u.Turns < 0 || u.Compactions < 0 {
		return fmt.Errorf("result usage has a negative count: %+v", u)
	}
	if u.CostUSD < 0 || math.IsNaN(u.CostUSD) || math.IsInf(u.CostUSD, 0) {
		return fmt.Errorf("result cost %v is not a finite, non-negative number", u.CostUSD)
	}
	switch r.Failure {
	case "":
	case FailureAgent, FailureTransient, FailureQuota, FailureTokenLimit, FailureTurnLimit:
		if r.Status != StatusFailed {
			return fmt.Errorf("result status %q has a failure kind %q", r.Status, r.Failure)
		}
	default:
		return fmt.Errorf("result failure kind %q is not agent, transient, quota, token-limit or turn-limit", r.Failure)
	}
	if len(r.Output) > MaxOutput {
		return fmt.Errorf("result output is %d bytes, over the limit of %d", len(r.Output), MaxOutput)
	}
	return nil
}
