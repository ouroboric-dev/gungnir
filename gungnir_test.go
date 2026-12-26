package gungnir

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestResultValidateRefusesWhatCouldPassForSuccess(t *testing.T) {
	bad := map[string]Result{
		"no status":       {},
		"unknown status":  {Status: "passed"},
		"negative tokens": {Status: StatusOK, Usage: Usage{InTok: -1}},
		"negative turns":  {Status: StatusOK, Usage: Usage{Turns: -1}},
		"NaN cost":        {Status: StatusOK, Usage: Usage{CostUSD: math.NaN()}},
		"infinite cost":   {Status: StatusOK, Usage: Usage{CostUSD: math.Inf(1)}},
	}
	for name, r := range bad {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
	for _, s := range []Status{StatusOK, StatusFailed} {
		if err := (Result{Status: s}).Validate(); err != nil {
			t.Errorf("status %s: Validate() = %v, want nil", s, err)
		}
	}
}

func TestUsageCompactions(t *testing.T) {
	got, err := json.Marshal(Usage{Turns: 3, Compactions: 2})
	if err != nil || !strings.Contains(string(got), `"compactions":2`) {
		t.Fatalf("Marshal() = %s, %v, want compactions 2", got, err)
	}
	var back Usage
	if err := json.Unmarshal(got, &back); err != nil || back.Compactions != 2 {
		t.Errorf("round trip = %+v, %v", back, err)
	}
	none, _ := json.Marshal(Usage{Turns: 3})
	if strings.Contains(string(none), "compactions") {
		t.Errorf("a usage without compactions encodes %s, want no compactions key", none)
	}
	sum := Usage{Compactions: 1}.Add(Usage{Compactions: 2})
	if sum.Compactions != 3 {
		t.Errorf("Add() compactions = %d, want 3", sum.Compactions)
	}
	if err := (Result{Status: StatusOK, Usage: Usage{Compactions: -1}}).Validate(); err == nil {
		t.Error("negative compactions: Validate() = nil")
	}
}

func TestUsageAdd(t *testing.T) {
	got := Usage{InTok: 1, OutTok: 2, CacheTok: 3, Turns: 4, CostUSD: 0.5}.
		Add(Usage{InTok: 10, OutTok: 20, CacheTok: 30, Turns: 40, CostUSD: 0.25, CostEstimated: true})
	want := Usage{InTok: 11, OutTok: 22, CacheTok: 33, Turns: 44, CostUSD: 0.75, CostEstimated: true}
	if got != want {
		t.Errorf("Add() = %+v, want %+v", got, want)
	}
}

func TestHardGatesAreTheSpecList(t *testing.T) {
	hard := []Gate{"deploy-prod", "store-submit", "real-secrets-or-user-data", "budget-cap",
		"external-input", "policy-violation", "shrink-guard", "guardrail-change", "repo-admin", "part-done"}
	for _, g := range Gates() {
		if g.Hard() != slices.Contains(hard, g) {
			t.Errorf("%s.Hard() = %v, want %v", g, g.Hard(), !g.Hard())
		}
		if !g.Known() {
			t.Errorf("%s.Known() = false", g)
		}
	}
	if len(Gates()) != 20 {
		t.Errorf("len(Gates()) = %d, want 20", len(Gates()))
	}
	if Gate("nope").Known() || Gate("nope").Hard() {
		t.Error(`Gate("nope") is known or hard`)
	}
}

func TestModes(t *testing.T) {
	if !ModeUnattended.Looser(ModeKeyPoints) || !ModeKeyPoints.Looser(ModeStepByStep) {
		t.Error("want unattended looser than key-points, and key-points looser than step-by-step")
	}
	if ModeStepByStep.Looser(ModeKeyPoints) || ModeKeyPoints.Looser(ModeKeyPoints) {
		t.Error("a tighter or equal mode is not looser")
	}
	if m, err := ParseMode("key-points"); err != nil || m != ModeKeyPoints {
		t.Errorf(`ParseMode("key-points") = %q, %v`, m, err)
	}
	if _, err := ParseMode("fast"); err == nil {
		t.Error(`ParseMode("fast") = nil error`)
	}
}

func TestFindingValidate(t *testing.T) {
	good := Finding{ID: "F1", Source: "reviewer-spec", Severity: SeverityMajor,
		Location: "api/auth.go:42-48", Claim: "the PIN is not throttled", Status: FindingOpen}
	if err := good.Validate(); err != nil {
		t.Fatalf("good finding: %v", err)
	}
	bad := map[string]func(*Finding){
		"no location":                    func(f *Finding) { f.Location = "" },
		"location without line":          func(f *Finding) { f.Location = "api/auth.go" },
		"a vertical tab in the location": func(f *Finding) { f.Location = "api/a\vuth.go:1" },
		"unknown severity":               func(f *Finding) { f.Severity = "critical" },
		"fixed with no proof":            func(f *Finding) { f.Status = FindingFixed },
		"unknown status":                 func(f *Finding) { f.Status = "closed" },
		"no id":                          func(f *Finding) { f.ID = "" },
	}
	for name, change := range bad {
		f := good
		change(&f)
		if err := f.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
	fixed := good
	fixed.Status, fixed.Proof = FindingFixed, "api/auth.go:44 limits tries; check run 7 rung 4 passed"
	if err := fixed.Validate(); err != nil {
		t.Errorf("fixed with proof: %v", err)
	}
}

func TestAResultNamesHowItFailed(t *testing.T) {
	for _, k := range []FailureKind{"", FailureAgent, FailureTransient, FailureQuota, FailureTokenLimit, FailureTurnLimit} {
		if err := (Result{Status: StatusFailed, Failure: k}).Validate(); err != nil {
			t.Errorf("failure %q: Validate() = %v, want nil", k, err)
		}
	}
	bad := map[string]Result{
		"a kind on a success":   {Status: StatusOK, Failure: FailureQuota},
		"an unknown kind":       {Status: StatusFailed, Failure: "flaky"},
		"infra is not a result": {Status: StatusFailed, Failure: FailureInfra},
		"an answer too long":    {Status: StatusOK, Output: strings.Repeat("x", MaxOutput+1)},
	}
	for name, r := range bad {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
	err := (Result{Status: StatusFailed, Failure: "flaky"}).Validate()
	if err == nil || !strings.Contains(err.Error(), "turn-limit") {
		t.Errorf("the unknown-kind error must list turn-limit: %v", err)
	}
	if err := (Result{Status: StatusOK, Output: strings.Repeat("x", MaxOutput)}).Validate(); err != nil {
		t.Errorf("an answer at the limit: Validate() = %v, want nil", err)
	}
}

func TestFailureOfReadsASessionError(t *testing.T) {
	quota := fmt.Errorf("wrapped: %w", &SessionError{Kind: FailureQuota, Err: errors.New("credits used up"), Usage: Usage{Turns: 3}})
	cases := map[string]struct {
		err  error
		want FailureKind
	}{
		"a quota error":            {quota, FailureQuota},
		"a token limit":            {&SessionError{Kind: FailureTokenLimit, Err: errors.New("400000 tokens used")}, FailureTokenLimit},
		"a turn limit":             {&SessionError{Kind: FailureTurnLimit, Err: errors.New("30 turns used")}, FailureTurnLimit},
		"an infra error":           {&SessionError{Kind: FailureInfra, Err: errors.New("podman")}, FailureInfra},
		"a session error w/o kind": {&SessionError{Err: errors.New("x")}, FailureAgent},
		"a plain error":            {errors.New("exit 1"), FailureAgent},
	}
	for name, c := range cases {
		if got := FailureOf(c.err); got != c.want {
			t.Errorf("%s: FailureOf() = %q, want %q", name, got, c.want)
		}
	}
	var se *SessionError
	if !errors.As(quota, &se) || se.Usage.Turns != 3 || !strings.Contains(quota.Error(), "credits used up") {
		t.Errorf("the usage and the message must survive wrapping: %v", quota)
	}
}

func TestEscalationIsASoftApprovalPoint(t *testing.T) {
	if GateEscalation != "escalation" || !GateEscalation.Known() || GateEscalation.Hard() {
		t.Errorf("escalation: known %v, hard %v; want a known, soft approval point", GateEscalation.Known(), GateEscalation.Hard())
	}
}

func TestAFindingsTextsAreBounded(t *testing.T) {
	good := Finding{ID: "F1", Source: "spec", Severity: SeverityMajor, Location: "api/auth.go:42", Claim: strings.Repeat("é", MaxClaim), Status: FindingFixed, Proof: strings.Repeat("p", MaxProof)}
	if err := good.Validate(); err != nil {
		t.Fatalf("a finding at every limit: %v", err)
	}
	for name, change := range map[string]func(*Finding){
		"an id too long":      func(f *Finding) { f.ID = strings.Repeat("i", MaxID+1) },
		"a source too long":   func(f *Finding) { f.Source = strings.Repeat("s", MaxSource+1) },
		"a location too long": func(f *Finding) { f.Location = strings.Repeat("l", MaxLocation) + ":1" },
		"a claim too long":    func(f *Finding) { f.Claim = strings.Repeat("c", MaxClaim+1) },
		"a proof too long":    func(f *Finding) { f.Proof = strings.Repeat("p", MaxProof+1) },
	} {
		f := good
		change(&f)
		if err := f.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
}
