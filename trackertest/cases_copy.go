package trackertest

import (
	"context"
	"errors"
	"slices"

	"github.com/ouroboric-dev/gungnir"
)

// The cases of version 2 of the protocol: its versions, its settings and the news about the adapter's copy.

// refusedVersionText is the comment or title of the change that version-refused sends.
const refusedVersionText = "trackertest refused version"

// apply returns the target and the token of s as the fault plan changes them.
func (p FaultPlan) apply(s Seeded) (*gungnir.TrackerTarget, string) {
	target, token := s.Target, s.Token
	if p.Target != nil {
		target = p.Target
	}
	if p.Token != "" {
		token = p.Token
	}
	return target, token
}

// unchanged says why the item key no longer is as before, or "". A setup that cannot inspect says nothing.
func unchanged(ctx context.Context, e *env, key string, before Inspection, inspect bool) string {
	if !inspect {
		return ""
	}
	after, err := e.cfg.Setup.Inspect(ctx, key)
	if err != nil {
		return "inspect " + key + ": " + err.Error()
	}
	if after.State != before.State || after.Title != before.Title || after.Body != before.Body ||
		!slices.Equal(after.Comments, before.Comments) {
		return "the item " + key + " changed"
	}
	return ""
}

// look inspects key; false without an error when the setup cannot.
func look(ctx context.Context, e *env, key string) (Inspection, bool, error) {
	in, err := e.cfg.Setup.Inspect(ctx, key)
	if errors.Is(err, ErrUnsupported) {
		return in, false, nil
	}
	return in, err == nil, err
}

// change is an update of key that the adapter says it can make: a comment, else a new title.
func (e *env) change(caseName string, target *gungnir.TrackerTarget, key, text string) gungnir.TrackerRequest {
	req := gungnir.TrackerRequest{Op: gungnir.TrackerOpUpdate, Target: target, Key: key}
	if e.st.can.Comment {
		req.ID, req.Comment = e.st.newID(caseName), text
	} else {
		req.Title = text
	}
	return req
}

// wantInvalid says why ans is not the error invalid, or "".
func wantInvalid(op gungnir.TrackerOp, ans gungnir.TrackerAnswer) string {
	switch {
	case ans.Error == nil:
		return string(op) + ": want error kind invalid, got no error"
	case ans.Error.Kind != gungnir.TrackerErrorInvalid:
		return string(op) + ": want error kind invalid, got " + string(ans.Error.Kind)
	}
	return ""
}

// caseVersionRefused sends an update of a version the adapter does not list: 2 to an adapter without it, else the
// first number above its list. It wants invalid, in version 1, and nothing changed.
func caseVersionRefused(ctx context.Context, e *env) outcome {
	if e.st.can == nil {
		return skip("describe failed")
	}
	version := gungnir.TrackerProtocolVersionSettings
	if slices.Contains(e.st.versions, version) {
		version = slices.Max(e.st.versions) + 1
	}
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		key := s.Keys[0]
		before, inspect, err := look(ctx, e, key)
		if err != nil {
			return fail("inspect %s: %v", key, err)
		}
		req := e.change("version-refused", s.Target, key, refusedVersionText)
		req.Version = version
		ans, err := runRequest(ctx, e.cfg, e.st, s.Token, req, gungnir.TrackerProtocolVersion)
		if err != nil {
			return fail("%v", err)
		}
		if why := wantInvalid(req.Op, ans); why != "" {
			return fail("version %d: %s", version, why)
		}
		if why := unchanged(ctx, e, key, before, inspect); why != "" {
			return fail("version %d: refused, and %s", version, why)
		}
		return pass()
	})
}

// caseSettingsRefused sends a get and an update with settings the setup says the adapter refuses.
func caseSettingsRefused(ctx context.Context, e *env) outcome {
	setup, ok := e.cfg.Setup.(SettingsSetup)
	if !ok {
		return skip("the setup names no settings to refuse (it is no SettingsSetup)")
	}
	if e.st.can == nil {
		return skip("describe failed")
	}
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		bad, err := setup.BadSettings(ctx)
		if errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot name settings to refuse (BadSettings: " + ErrUnsupported.Error() + ")")
		}
		if err != nil {
			return fail("bad settings: %v", err)
		}
		if len(bad) == 0 {
			return fail("bad settings: the setup returned none")
		}
		if !slices.Contains(e.st.versions, gungnir.TrackerProtocolVersionSettings) {
			return fail("the setup names settings, and describe does not list version %d", gungnir.TrackerProtocolVersionSettings)
		}
		var target gungnir.TrackerTarget
		if s.Target != nil {
			target = *s.Target
		}
		target.Settings = bad
		key := s.Keys[0]
		before, inspect, err := look(ctx, e, key)
		if err != nil {
			return fail("inspect %s: %v", key, err)
		}
		for _, req := range []gungnir.TrackerRequest{
			{Op: gungnir.TrackerOpGet, Target: &target, Key: key},
			e.change("settings-refused", &target, key, "trackertest refused settings"),
		} {
			ans, err := runOne(ctx, e.cfg, e.st, s.Token, req)
			if err != nil {
				return fail("%v", err)
			}
			if why := wantInvalid(req.Op, ans); why != "" {
				return fail("settings the adapter must refuse: %s", why)
			}
		}
		if why := unchanged(ctx, e, key, before, inspect); why != "" {
			return fail("update: refused, and %s", why)
		}
		return pass()
	})
}

// caseNotSent makes a change while it cannot be sent: it is made, and the update and a get after it say not_sent.
func caseNotSent(ctx context.Context, e *env) outcome {
	if e.st.can == nil {
		return skip("describe failed")
	}
	can := *e.st.can
	if !can.Edit && !can.Comment && !can.State {
		return skip("the adapter does not say it can change anything")
	}
	items := []SeedItem{readyItem, {Title: "second item", Body: "body", Stage: gungnir.TrackerStageActive}}
	return e.withTracker(ctx, SeedRequest{Items: items}, func(s Seeded) outcome {
		if len(s.Keys) < 2 || len(s.States) < 2 {
			return fail("seed: want two items")
		}
		plan, err := e.cfg.Setup.Fault(ctx, FaultNotSent)
		if errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot provoke a change that is not sent (Fault: " + ErrUnsupported.Error() + ")")
		}
		if err != nil {
			return fail("fault %s: %v", FaultNotSent, err)
		}
		target, token := plan.apply(s)
		key := s.Keys[0]
		_, inspect, err := look(ctx, e, key)
		if err != nil {
			return fail("inspect %s: %v", key, err)
		}
		if !inspect {
			return skip("the setup cannot inspect the tracker (Inspect: " + ErrUnsupported.Error() + ")")
		}
		const text = "trackertest not sent"
		req := gungnir.TrackerRequest{Op: gungnir.TrackerOpUpdate, Target: target, Key: key}
		var made func(Inspection) bool
		switch {
		case can.Edit:
			req.Title = text
			made = func(in Inspection) bool { return in.Title == text }
		case can.Comment:
			req.ID, req.Comment = e.st.newID("not-sent"), text
			made = func(in Inspection) bool { return slices.Contains(in.Comments, text) }
		default:
			if s.States[0] == s.States[1] {
				return skip("the setup maps ready and active to the same state")
			}
			req.State = s.States[1]
			made = func(in Inspection) bool { return in.State == s.States[1] }
		}
		ans, err := runOne(ctx, e.cfg, e.st, token, req)
		switch {
		case err != nil:
			return fail("%v", err)
		case ans.Error != nil:
			return fail("update: a change that is made and not sent is no error, got %v", ans.Error)
		case ans.NotSent == "":
			return fail("update: the answer holds no not_sent")
		}
		in, err := e.cfg.Setup.Inspect(ctx, key)
		if err != nil {
			return fail("inspect %s: %v", key, err)
		}
		if !made(in) {
			return fail("update: answered not_sent, and the item %s is not changed", key)
		}
		get, err := runOne(ctx, e.cfg, e.st, token, gungnir.TrackerRequest{Op: gungnir.TrackerOpGet, Target: target, Key: key})
		switch {
		case err != nil:
			return fail("%v", err)
		case get.Error != nil:
			return fail("get: %v", get.Error)
		case get.NotSent == "":
			return fail("get: the answer holds no not_sent, and the change is still not sent")
		}
		return pass()
	})
}

// caseStaleRead reads while the copy cannot be brought up to date: the item comes, and stale says why.
func caseStaleRead(ctx context.Context, e *env) outcome {
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		plan, err := e.cfg.Setup.Fault(ctx, FaultStale)
		if errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot provoke a stale read (Fault: " + ErrUnsupported.Error() + ")")
		}
		if err != nil {
			return fail("fault %s: %v", FaultStale, err)
		}
		target, token := plan.apply(s)
		key := s.Keys[0]
		get, err := runOne(ctx, e.cfg, e.st, token, gungnir.TrackerRequest{Op: gungnir.TrackerOpGet, Target: target, Key: key})
		switch {
		case err != nil:
			return fail("%v", err)
		case get.Error != nil:
			return fail("get: a stale read answers from the copy, got %v", get.Error)
		case get.Item == nil || get.Item.Key != key:
			return fail("get %s: the answer does not hold the item", key)
		case get.Stale == "":
			return fail("get: the answer holds no stale")
		}
		return pass()
	})
}
