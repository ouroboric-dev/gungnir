package trackertest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// env is what one case works with.
type env struct {
	cfg Config
	st  *state
}

// outcome is what a case returns.
type outcome struct {
	status Status
	reason string
}

func pass() outcome                        { return outcome{status: Passed} }
func fail(format string, a ...any) outcome { return outcome{Failed, fmt.Sprintf(format, a...)} }

type testCase struct {
	name string
	run  func(ctx context.Context, e *env) outcome
}

// cases is the ordered table of cases.
var cases = []testCase{
	{"describe", caseDescribe},
	{"required-fields", caseRequiredFields},
	{"list-pages", caseListPages},
	{"write-refused", caseWriteRefused},
	{"update-moved", caseUpdateMoved},
	{"update-once", caseUpdateOnce},
	{"update-edit", caseUpdateEdit},
	{"add-once", caseAddOnce},
	{"delete", caseDelete},
	{"errors/not_found", caseErrNotFound},
	{"errors/credential_refused", caseErrCredentialRefused},
	{"errors/rate_limited", caseErrRateLimited},
	{"errors/unreachable", caseErrUnreachable},
	{"errors/unknown_state", caseErrUnknownState},
	{"errors/transition_refused", caseErrTransitionRefused},
	{"credential-redirect", caseCredentialRedirect},
	{"hostile-body", caseHostileBody},
	{"read-after-write", caseReadAfterWrite},
	{"unmapped-label", caseUnmappedLabel},
	{"version-refused", caseVersionRefused},
	{"settings-refused", caseSettingsRefused},
	{"not-sent", caseNotSent},
	{"stale-read", caseStaleRead},
	{"credential-not-in-output", caseCredentialNotInOutput},
	{"abilities", caseAbilities},
}

func checkConfig(cfg Config) error {
	if cfg.Program == "" {
		return errors.New("trackertest: config: program is empty")
	}
	if cfg.Setup == nil {
		return errors.New("trackertest: config: setup is nil")
	}
	return nil
}

// runCase runs one case; a case that needs a tracker seeds it and the clean-up runs also when the case fails.
func runCase(ctx context.Context, cfg Config, st *state, c testCase) CaseResult {
	o := c.run(ctx, &env{cfg: cfg, st: st})
	if o.status == "" {
		o = fail("the check did not run")
	}
	r := CaseResult{Name: c.name, Status: o.status, Reason: o.reason}
	if st.results == nil {
		st.results = map[string]CaseResult{}
	}
	st.results[c.name] = r
	return r
}

// withTracker seeds a tracker, calls fn with it and cleans up.
func (e *env) withTracker(ctx context.Context, req SeedRequest, fn func(Seeded) outcome) outcome {
	seeded, err := e.cfg.Setup.Seed(ctx, req)
	defer func() { _ = e.cfg.Setup.Cleanup(ctx) }()
	if err != nil {
		return fail("seed: %v", err)
	}
	e.st.addMapped(seeded.States)
	return fn(seeded)
}

// Check runs every case against the adapter and returns the Report; an error means an unusable config.
func Check(ctx context.Context, cfg Config) (Report, error) {
	if err := checkConfig(cfg); err != nil {
		return Report{}, err
	}
	st := &state{}
	var rep Report
	for _, c := range cases {
		rep.Cases = append(rep.Cases, runCase(ctx, cfg, st, c))
	}
	return rep, nil
}

// Run runs the same cases as Check, each as a subtest of t.
func Run(t *testing.T, cfg Config) Report {
	t.Helper()
	if err := checkConfig(cfg); err != nil {
		t.Fatal(err)
	}
	st := &state{}
	var rep Report
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runCase(t.Context(), cfg, st, c)
			rep.Cases = append(rep.Cases, r)
			switch r.Status {
			case Failed:
				t.Error(r.Reason)
			case Skipped:
				t.Skip(r.Reason)
			case Passed:
			}
		})
	}
	return rep
}

func caseDescribe(ctx context.Context, e *env) outcome {
	var items []SeedItem
	for _, stage := range gungnir.AllTrackerStages() {
		items = append(items, SeedItem{Title: "describe " + string(stage), Body: "body", Stage: stage})
	}
	return e.withTracker(ctx, SeedRequest{Items: items}, func(s Seeded) outcome {
		req := gungnir.TrackerRequest{Op: gungnir.TrackerOpDescribe, Target: s.Target}
		ans, err := runOne(ctx, e.cfg, e.st, s.Token, req)
		if err != nil {
			return fail("%v", err)
		}
		if ans.Error != nil {
			return fail("describe: %v", ans.Error)
		}
		if !slices.Contains(ans.Versions, gungnir.TrackerProtocolVersion) {
			return fail("describe: versions %v do not hold %d", ans.Versions, gungnir.TrackerProtocolVersion)
		}
		if s.Target != nil && len(s.Target.Settings) > 0 && !slices.Contains(ans.Versions, gungnir.TrackerProtocolVersionSettings) {
			return fail("describe: versions %v do not hold %d, which settings need", ans.Versions, gungnir.TrackerProtocolVersionSettings)
		}
		if ans.Can == nil {
			return fail("describe: the answer has no can")
		}
		e.st.versions = ans.Versions
		e.st.can = ans.Can
		return pass()
	})
}
