package trackertest

import (
	"context"
	"errors"
	"slices"

	"github.com/ouroboric-dev/gungnir"
)

// canWrite says why the adapter cannot do a part of update or add, or "" when it can.
func canWrite(e *env, what string, has func(gungnir.TrackerCan) bool) string {
	if e.st.can == nil || !has(*e.st.can) {
		return "the adapter does not say it can " + what
	}
	return ""
}

// refusal is the request a case sends for an ability the adapter claims false; key is the item it must leave as it
// was, or "" for an add.
type refusal struct {
	req gungnir.TrackerRequest
	key string
}

// checkRefused seeds items, sends the request build makes and wants the error kind unsupported and nothing changed.
func checkRefused(ctx context.Context, e *env, ability string, items []SeedItem, build func(Seeded) (refusal, bool)) outcome {
	return e.withTracker(ctx, SeedRequest{Items: items}, func(s Seeded) outcome {
		r, ok := build(s)
		if !ok {
			return fail("seed: the items are not all seeded")
		}
		var before Inspection
		inspect := r.key != ""
		if inspect {
			var err error
			before, err = e.cfg.Setup.Inspect(ctx, r.key)
			if errors.Is(err, ErrUnsupported) {
				inspect = false
			} else if err != nil {
				return fail("inspect %s: %v", r.key, err)
			}
		}
		op := string(r.req.Op)
		ans, err := runOne(ctx, e.cfg, e.st, s.Token, r.req)
		if err != nil {
			return fail("%v", err)
		}
		if ans.Error == nil || ans.Error.Kind != gungnir.TrackerErrorUnsupported {
			got := "no error"
			if ans.Error != nil {
				got = string(ans.Error.Kind)
			}
			return fail("%s: can.%s is false, want error kind %s, got %s", op, ability, gungnir.TrackerErrorUnsupported, got)
		}
		changed := false
		switch {
		case inspect:
			after, err := e.cfg.Setup.Inspect(ctx, r.key)
			changed = err != nil || after.State != before.State || after.Title != before.Title ||
				after.Body != before.Body || !slices.Equal(after.Comments, before.Comments)
		case r.key == "":
			list, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpList, Target: s.Target, States: []string{r.req.State}})
			if err != nil {
				return fail("%v", err)
			}
			if list.Error != nil {
				return fail("list: %v", list.Error)
			}
			for _, it := range list.Items {
				changed = changed || it.Title == r.req.Title
			}
		}
		if changed {
			return fail("%s: can.%s is false but the item changed", op, ability)
		}
		return pass()
	})
}

func caseWriteRefused(ctx context.Context, e *env) outcome {
	if r := canWrite(e, "comment", func(c gungnir.TrackerCan) bool { return c.Comment }); r != "" {
		return skip(r)
	}
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		plan, err := e.cfg.Setup.Fault(ctx, FaultWriteRefused)
		if errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot provoke a refused write (Fault: " + ErrUnsupported.Error() + ")")
		}
		if err != nil {
			return fail("fault %s: %v", FaultWriteRefused, err)
		}
		target, token := s.Target, s.Token
		if plan.Target != nil {
			target = plan.Target
		}
		if plan.Token != "" {
			token = plan.Token
		}
		ans, err := runOne(ctx, e.cfg, e.st, token, gungnir.TrackerRequest{
			Op: gungnir.TrackerOpUpdate, Target: target, Key: s.Keys[0],
			ID: e.st.newID("write-refused"), Comment: "write refused",
		})
		if err != nil {
			return fail("%v", err)
		}
		if ans.Error == nil {
			return fail("update: the tracker refused the write but the answer reports no error")
		}
		return pass()
	})
}

func caseUpdateMoved(ctx context.Context, e *env) outcome {
	if e.st.can == nil {
		return skip("describe failed")
	}
	if !e.st.can.State {
		items := []SeedItem{readyItem, {Title: "second item", Body: "body", Stage: gungnir.TrackerStageActive}}
		return checkRefused(ctx, e, "state", items, func(s Seeded) (refusal, bool) {
			if len(s.Keys) < 2 || len(s.States) < 2 {
				return refusal{}, false
			}
			return refusal{gungnir.TrackerRequest{
				Op: gungnir.TrackerOpUpdate, Target: s.Target, Key: s.Keys[0],
				ID: e.st.newID("update-moved"), State: s.States[1], Expected: s.States[0],
			}, s.Keys[0]}, true
		})
	}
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
		ans, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{
			Op: gungnir.TrackerOpUpdate, Target: s.Target, Key: s.Keys[0],
			ID: e.st.newID("update-moved"), State: b, Expected: b,
		})
		if err != nil {
			return fail("%v", err)
		}
		switch {
		case ans.Error == nil:
			if in, ierr := e.cfg.Setup.Inspect(ctx, s.Keys[0]); ierr == nil && in.State != a {
				return fail("update: the item moved from %s to %s though it was not in the expected state", a, in.State)
			}
			return fail("update: want error kind %s, got no error", gungnir.TrackerErrorMoved)
		case ans.Error.Kind != gungnir.TrackerErrorMoved:
			return fail("update: want error kind %s, got %s", gungnir.TrackerErrorMoved, ans.Error.Kind)
		case ans.Error.State != a:
			return fail("update: error %s has state %s, want %s", gungnir.TrackerErrorMoved, ans.Error.State, a)
		}
		in, err := e.cfg.Setup.Inspect(ctx, s.Keys[0])
		if errors.Is(err, ErrUnsupported) {
			return pass()
		}
		if err != nil {
			return fail("inspect %s: %v", s.Keys[0], err)
		}
		if in.State != a {
			return fail("update: the item moved from %s to %s though it was not in the expected state", a, in.State)
		}
		return pass()
	})
}

func caseUpdateOnce(ctx context.Context, e *env) outcome {
	if e.st.can == nil {
		return skip("describe failed")
	}
	if !e.st.can.Comment {
		return checkRefused(ctx, e, "comment", []SeedItem{readyItem}, func(s Seeded) (refusal, bool) {
			if len(s.Keys) == 0 {
				return refusal{}, false
			}
			return refusal{gungnir.TrackerRequest{
				Op: gungnir.TrackerOpUpdate, Target: s.Target, Key: s.Keys[0],
				ID: e.st.newID("update-once"), Comment: "update once",
			}, s.Keys[0]}, true
		})
	}
	if r := canWrite(e, "comment", func(c gungnir.TrackerCan) bool { return c.Comment }); r != "" {
		return skip(r)
	}
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		key := s.Keys[0]
		if _, err := e.cfg.Setup.Inspect(ctx, key); errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot inspect the tracker (Inspect: " + ErrUnsupported.Error() + ")")
		}
		const text = "update once"
		req := gungnir.TrackerRequest{
			Op: gungnir.TrackerOpUpdate, Target: s.Target, Key: key,
			ID: e.st.newID("update-once"), Comment: text,
		}
		for range 2 {
			ans, err := runOne(ctx, e.cfg, e.st, s.Token, req)
			if err != nil {
				return fail("%v", err)
			}
			if ans.Error != nil {
				return fail("update: %v", ans.Error)
			}
		}
		in, err := e.cfg.Setup.Inspect(ctx, key)
		if err != nil {
			return fail("inspect %s: %v", key, err)
		}
		n := 0
		for _, c := range in.Comments {
			if c == text {
				n++
			}
		}
		if n != 1 {
			return fail("update: the same id sent twice left %d comments on %s, want 1", n, key)
		}
		return pass()
	})
}

func caseUpdateEdit(ctx context.Context, e *env) outcome {
	if e.st.can == nil {
		return skip("describe failed")
	}
	if !e.st.can.Edit {
		return checkRefused(ctx, e, "edit", []SeedItem{readyItem}, func(s Seeded) (refusal, bool) {
			if len(s.Keys) == 0 {
				return refusal{}, false
			}
			return refusal{gungnir.TrackerRequest{
				Op: gungnir.TrackerOpUpdate, Target: s.Target, Key: s.Keys[0],
				ID: e.st.newID("update-edit"), Title: "trackertest edited title",
			}, s.Keys[0]}, true
		})
	}
	if r := canWrite(e, "edit", func(c gungnir.TrackerCan) bool { return c.Edit }); r != "" {
		return skip(r)
	}
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		key := s.Keys[0]
		if _, err := e.cfg.Setup.Inspect(ctx, key); errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot inspect the tracker (Inspect: " + ErrUnsupported.Error() + ")")
		}
		const title, body = "trackertest edited title", "edited body"
		b := body
		ans, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{
			Op: gungnir.TrackerOpUpdate, Target: s.Target, Key: key,
			ID: e.st.newID("update-edit"), Title: title, Body: &b,
		})
		if err != nil {
			return fail("%v", err)
		}
		if ans.Error != nil {
			return fail("update: %v", ans.Error)
		}
		in, err := e.cfg.Setup.Inspect(ctx, key)
		if err != nil {
			return fail("inspect %s: %v", key, err)
		}
		if in.Title != title {
			return fail("update %s: Inspect shows title %q, want %q", key, in.Title, title)
		}
		if in.Body != body {
			return fail("update %s: Inspect shows body %q, want %q", key, in.Body, body)
		}
		return pass()
	})
}
