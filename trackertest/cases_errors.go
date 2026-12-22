package trackertest

import (
	"context"
	"errors"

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
