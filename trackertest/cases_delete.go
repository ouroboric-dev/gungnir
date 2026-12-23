package trackertest

import (
	"context"
	"errors"

	"github.com/ouroboric-dev/gungnir"
)

// caseDelete wants a deleted item gone, and the other items kept; an adapter that answers unsupported must have
// removed nothing.
func caseDelete(ctx context.Context, e *env) outcome {
	if e.st.can == nil {
		return skip("describe failed")
	}
	if !e.st.can.Delete {
		return checkRefused(ctx, e, "delete", []SeedItem{readyItem}, func(s Seeded) (refusal, bool) {
			if len(s.Keys) == 0 {
				return refusal{}, false
			}
			return refusal{gungnir.TrackerRequest{Op: gungnir.TrackerOpDelete, Target: s.Target, Key: s.Keys[0]}, s.Keys[0]}, true
		})
	}
	if r := canWrite(e, "delete", func(c gungnir.TrackerCan) bool { return c.Delete }); r != "" {
		return skip(r)
	}
	items := []SeedItem{readyItem, {Title: "second item", Body: "body", Stage: gungnir.TrackerStageReady}}
	return e.withTracker(ctx, SeedRequest{Items: items}, func(s Seeded) outcome {
		if len(s.Keys) < 2 {
			return fail("seed: want two items")
		}
		first, second := s.Keys[0], s.Keys[1]
		if _, err := e.cfg.Setup.Inspect(ctx, first); errors.Is(err, ErrUnsupported) {
			return skip("the setup cannot inspect the tracker (Inspect: " + ErrUnsupported.Error() + ")")
		}
		ans, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{
			Op: gungnir.TrackerOpDelete, Target: s.Target, Key: first,
		})
		if err != nil {
			return fail("%v", err)
		}
		if ans.Error != nil && ans.Error.Kind != gungnir.TrackerErrorUnsupported {
			return fail("delete: want no error or error kind %s, got %s", gungnir.TrackerErrorUnsupported, ans.Error.Kind)
		}
		got, err := runOne(ctx, e.cfg, e.st, s.Token, getReq(s, first))
		if err != nil {
			return fail("%v", err)
		}
		if ans.Error != nil {
			if got.Error != nil || got.Item == nil {
				return fail("delete %s: answered unsupported but get no longer finds the item", first)
			}
			return pass()
		}
		if got.Error == nil || got.Error.Kind != gungnir.TrackerErrorNotFound {
			return fail("delete %s: get answers the item after delete, want not_found", first)
		}
		if _, err := e.cfg.Setup.Inspect(ctx, first); err == nil {
			return fail("delete %s: Inspect still finds the item", first)
		}
		other, err := runOne(ctx, e.cfg, e.st, s.Token, getReq(s, second))
		if err != nil {
			return fail("%v", err)
		}
		if other.Error != nil {
			return fail("delete %s: get of %s answers %v, want the item", first, second, other.Error)
		}
		if other.Item == nil {
			return fail("delete %s: get of %s answers no item, want the item", first, second)
		}
		return pass()
	})
}
