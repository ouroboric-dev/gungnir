package trackertest

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ouroboric-dev/gungnir"
)

// The cases of version 2 of the protocol: its versions, its settings and the news about the adapter's copy.

// twoItems seeds an item of each of two stages, so that there is a state to move the first one to.
var twoItems = []SeedItem{readyItem, {Title: "second item", Body: "body", Stage: gungnir.TrackerStageActive}}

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

// look inspects key; false without an error when the setup cannot.
func look(ctx context.Context, e *env, key string) (Inspection, bool, error) {
	in, err := e.cfg.Setup.Inspect(ctx, key)
	if errors.Is(err, ErrUnsupported) {
		return in, false, nil
	}
	return in, err == nil, err
}

// probe is a change that an adapter must refuse, and the watch that tells whether it was made all the same.
type probe struct {
	req gungnir.TrackerRequest
	// changed says why the item is no longer as before, or "".
	changed func() string
	// unchecked, when not empty, says that nothing can tell whether the change was made.
	unchecked string
}

// newProbe makes an update of the first seeded item and notes the item as it is. A setup that inspects sees every
// part of an item, so the change is a comment where the adapter can make one. Without it a get tells, which shows the
// title, the body and the state: the change is a title, else a move. An adapter that only comments gets a comment,
// and then what it changed is not checked.
func (e *env) newProbe(ctx context.Context, caseName string, s Seeded, target *gungnir.TrackerTarget, text string) (probe, error) {
	key, can := s.Keys[0], *e.st.can
	before, inspect, err := look(ctx, e, key)
	if err != nil {
		return probe{}, fmt.Errorf("inspect %s: %w", key, err)
	}
	p := probe{req: gungnir.TrackerRequest{Op: gungnir.TrackerOpUpdate, Target: target, Key: key}}
	move := can.State && len(s.States) > 1 && s.States[0] != s.States[1]
	switch {
	case inspect && can.Comment:
		p.req.ID, p.req.Comment = e.st.newID(caseName), text
	case can.Edit:
		p.req.Title = text
	case move:
		p.req.State, p.req.Expected = s.States[1], s.States[0]
	case can.Comment:
		p.req.ID, p.req.Comment = e.st.newID(caseName), text
		p.unchecked = "the setup cannot inspect, and a get shows no comment"
	case can.State:
		p.req.Title = text
		p.unchecked = "the setup cannot inspect and seeded no second state to move to"
	default:
		p.req.Title = text // the adapter claims no change, so a title that a get shows is as good as any
	}
	if inspect {
		p.changed = func() string {
			after, err := e.cfg.Setup.Inspect(ctx, key)
			switch {
			case err != nil:
				return "inspect " + key + ": " + err.Error()
			case after.State != before.State || after.Title != before.Title || after.Body != before.Body ||
				!slices.Equal(after.Comments, before.Comments):
				return "the item " + key + " changed"
			}
			return ""
		}
		return p, nil
	}
	read := func() (gungnir.TrackerWireItem, error) {
		ans, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpGet, Target: s.Target, Key: key})
		switch {
		case err != nil:
			return gungnir.TrackerWireItem{}, err
		case ans.Error != nil:
			return gungnir.TrackerWireItem{}, fmt.Errorf("get %s: %w", key, ans.Error)
		case ans.Item == nil:
			return gungnir.TrackerWireItem{}, fmt.Errorf("get %s: the answer holds no item", key)
		}
		return *ans.Item, nil
	}
	first, err := read()
	if err != nil {
		return probe{}, err
	}
	p.changed = func() string {
		after, err := read()
		switch {
		case err != nil:
			return err.Error()
		case after.State != first.State || after.Title != first.Title || after.Body != first.Body:
			return "the item " + key + " changed"
		}
		return ""
	}
	return p, nil
}

// refused is the outcome of a probe that was answered invalid.
func (p probe) refused(why string) outcome {
	if changed := p.changed(); changed != "" {
		return fail("%s: refused, and %s", why, changed)
	}
	if p.unchecked != "" {
		return skip("the adapter answers invalid; that nothing changed is not checked: " + p.unchecked)
	}
	return pass()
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
	return e.withTracker(ctx, SeedRequest{Items: twoItems}, func(s Seeded) outcome {
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		p, err := e.newProbe(ctx, "version-refused", s, s.Target, refusedVersionText)
		if err != nil {
			return fail("%v", err)
		}
		req := p.req
		req.Version = version
		ans, err := runRequest(ctx, e.cfg, e.st, s.Token, req, gungnir.TrackerProtocolVersion)
		if err != nil {
			return fail("%v", err)
		}
		if why := wantInvalid(req.Op, ans); why != "" {
			return fail("version %d: %s", version, why)
		}
		return p.refused(fmt.Sprintf("version %d", version))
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
	return e.withTracker(ctx, SeedRequest{Items: twoItems}, func(s Seeded) outcome {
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
		p, err := e.newProbe(ctx, "settings-refused", s, &target, "trackertest refused settings")
		if err != nil {
			return fail("%v", err)
		}
		for _, req := range []gungnir.TrackerRequest{{Op: gungnir.TrackerOpGet, Target: &target, Key: p.req.Key}, p.req} {
			ans, err := runOne(ctx, e.cfg, e.st, s.Token, req)
			if err != nil {
				return fail("%v", err)
			}
			if why := wantInvalid(req.Op, ans); why != "" {
				return fail("settings the adapter must refuse: %s", why)
			}
		}
		return p.refused("update")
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
	return e.withTracker(ctx, SeedRequest{Items: twoItems}, func(s Seeded) outcome {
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
