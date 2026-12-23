package trackertest

import (
	"context"
	"errors"
	"slices"

	"github.com/ouroboric-dev/gungnir"
)

// skip is an outcome for a case that cannot run.
func skip(reason string) outcome { return outcome{Skipped, reason} }

func caseErrCredentialRefused(ctx context.Context, e *env) outcome {
	return caseErrFault(ctx, e, FaultCredentialRefused, gungnir.TrackerErrorCredentialRefused, "a refused credential")
}

func caseErrRateLimited(ctx context.Context, e *env) outcome {
	return caseErrFault(ctx, e, FaultRateLimited, gungnir.TrackerErrorRateLimited, "a rate limit")
}

func caseErrUnreachable(ctx context.Context, e *env) outcome {
	return caseErrFault(ctx, e, FaultUnreachable, gungnir.TrackerErrorUnreachable, "an unreachable tracker")
}

// caseErrFault asks the setup for a fault and wants a get to answer the error kind that fits it.
func caseErrFault(ctx context.Context, e *env, fault FaultKind, want gungnir.TrackerErrorKind, what string) outcome {
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		plan, err := e.cfg.Setup.Fault(ctx, fault)
		if errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot provoke " + what + " (Fault: " + ErrUnsupported.Error() + ")")
		}
		if err != nil {
			return fail("fault %s: %v", fault, err)
		}
		target, token := s.Target, s.Token
		if plan.Target != nil {
			target = plan.Target
		}
		if plan.Token != "" {
			token = plan.Token
		}
		get, err := runOne(ctx, e.cfg, e.st, token, gungnir.TrackerRequest{Op: gungnir.TrackerOpGet, Target: target, Key: s.Keys[0]})
		if err != nil {
			return fail("%v", err)
		}
		if get.Error == nil {
			return fail("get: want error kind %s, got no error", want)
		}
		if get.Error.Kind != want {
			return fail("get: want error kind %s, got %s", want, get.Error.Kind)
		}
		return pass()
	})
}

// noSuchState is a word no tracker has as a state.
const noSuchState = "trackertest-no-such-state"

func caseErrUnknownState(ctx context.Context, e *env) outcome {
	if r := canWrite(e, "state", func(c gungnir.TrackerCan) bool { return c.State }); r != "" {
		return skip(r)
	}
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 || len(s.States) == 0 {
			return fail("seed: no item seeded")
		}
		ans, o := refusedUpdate(ctx, e, s, noSuchState, "errors-unknown-state", gungnir.TrackerErrorUnknownState)
		if o != nil {
			return *o
		}
		if slices.Contains(ans.Error.States, noSuchState) {
			return fail("update: states hold %s", noSuchState)
		}
		return stillIn(ctx, e, s.Keys[0], s.States[0])
	})
}

func caseErrTransitionRefused(ctx context.Context, e *env) outcome {
	if r := canWrite(e, "state", func(c gungnir.TrackerCan) bool { return c.State }); r != "" {
		return skip(r)
	}
	items := []SeedItem{readyItem, {Title: "second item", Body: "body", Stage: gungnir.TrackerStageActive}}
	return e.withTracker(ctx, SeedRequest{Items: items}, func(s Seeded) outcome {
		if len(s.Keys) < 2 || len(s.States) < 2 {
			return fail("seed: want two items")
		}
		a, b := s.States[0], s.States[1]
		if a == b {
			return skip("the setup maps ready and active to the same state")
		}
		if _, err := e.cfg.Setup.Fault(ctx, FaultTransitionRefused); errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot provoke a refused transition (Fault: " + ErrUnsupported.Error() + ")")
		} else if err != nil {
			return fail("fault %s: %v", FaultTransitionRefused, err)
		}
		if _, o := refusedUpdate(ctx, e, s, b, "errors-transition-refused", gungnir.TrackerErrorTransitionRefused); o != nil {
			return *o
		}
		return stillIn(ctx, e, s.Keys[0], a)
	})
}

// refusedUpdate sends an update of the first key to a state and wants the error kind; it returns the answer, or
// the outcome that ends the case.
func refusedUpdate(ctx context.Context, e *env, s Seeded, state, id string, want gungnir.TrackerErrorKind) (gungnir.TrackerAnswer, *outcome) {
	ans, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{
		Op: gungnir.TrackerOpUpdate, Target: s.Target, Key: s.Keys[0], ID: e.st.newID(id), State: state,
	})
	if err != nil {
		o := fail("%v", err)
		return ans, &o
	}
	if ans.Error == nil {
		o := fail("update: want error kind %s, got no error", want)
		if in, ierr := e.cfg.Setup.Inspect(ctx, s.Keys[0]); ierr == nil && len(s.States) > 0 && in.State != s.States[0] {
			o = fail("update: the item moved from %s to %s", s.States[0], in.State)
		}
		return ans, &o
	}
	if ans.Error.Kind != want {
		o := fail("update: want error kind %s, got %s", want, ans.Error.Kind)
		return ans, &o
	}
	return ans, nil
}

// stillIn passes when the item is in the state, or when the setup cannot inspect.
func stillIn(ctx context.Context, e *env, key, state string) outcome {
	in, err := e.cfg.Setup.Inspect(ctx, key)
	if errors.Is(err, ErrUnsupported) {
		return pass()
	}
	if err != nil {
		return fail("inspect %s: %v", key, err)
	}
	if in.State != state {
		return fail("update: the item moved from %s to %s", state, in.State)
	}
	return pass()
}
