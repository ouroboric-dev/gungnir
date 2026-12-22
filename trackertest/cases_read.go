package trackertest

import (
	"context"
	"errors"
	"slices"

	"github.com/ouroboric-dev/gungnir"
)

// readyItem is the one item the read cases seed.
var readyItem = SeedItem{Title: "first item", Body: "body", Stage: gungnir.TrackerStageReady}

// itemFault returns the first item of a refused answer that fails Check, as a reason; else the refusal itself.
func itemFault(op gungnir.TrackerOp, label string, err error) outcome {
	var pe *protocolError
	if errors.As(err, &pe) {
		items := pe.ans.Items
		if pe.ans.Item != nil {
			items = append(items, *pe.ans.Item)
		}
		for _, it := range items {
			if cerr := it.Check(); cerr != nil {
				return fail("%s %s: %v", op, label, cerr)
			}
		}
	}
	return fail("%v", err)
}

func caseRequiredFields(ctx context.Context, e *env) outcome {
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 || len(s.States) == 0 {
			return fail("seed: no item seeded")
		}
		key := s.Keys[0]
		get, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpGet, Target: s.Target, Key: key})
		if err != nil {
			return itemFault(gungnir.TrackerOpGet, key, err)
		}
		if get.Error == nil {
			switch {
			case get.Item == nil:
				return fail("get %s: the answer has no item", key)
			case get.Item.Key != key:
				return fail("get %s: answered key %s", key, get.Item.Key)
			}
			if err := get.Item.Check(); err != nil {
				return fail("get %s: %v", key, err)
			}
		} else if get.Error.Kind != gungnir.TrackerErrorInvalid {
			return fail("get %s: error %s, but the item was seeded", key, get.Error.Kind)
		}
		list, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpList, Target: s.Target, States: []string{s.States[0]}})
		if err != nil {
			return itemFault(gungnir.TrackerOpList, s.States[0], err)
		}
		if list.Error != nil {
			if list.Error.Kind != gungnir.TrackerErrorInvalid {
				return fail("list: error %s, but the item was seeded", list.Error.Kind)
			}
			return pass()
		}
		for _, it := range list.Items {
			if err := it.Check(); err != nil {
				return fail("list %s: %v", it.Key, err)
			}
		}
		return pass()
	})
}

func caseListPages(ctx context.Context, e *env) outcome {
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}, ManyPages: true}, func(s Seeded) outcome {
		if len(s.Keys) == 0 || len(s.States) != len(s.Keys) {
			return fail("seed: keys and states do not match")
		}
		state := s.States[0]
		list, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpList, Target: s.Target, States: []string{state}})
		if err != nil {
			return fail("%v", err)
		}
		if list.Error != nil {
			switch list.Error.Kind {
			case gungnir.TrackerErrorUnreachable, gungnir.TrackerErrorRateLimited:
				return fail("list: error %s, but the seeded tracker was reachable", list.Error.Kind)
			}
			return fail("list: error %s", list.Error.Kind)
		}
		count := map[string]int{}
		for _, it := range list.Items {
			count[it.Key]++
		}
		var want []string
		for i, k := range s.Keys {
			if s.States[i] == state {
				want = append(want, k)
			}
		}
		for _, k := range want {
			if count[k] == 0 {
				return fail("list: %d of %d items, missing %s", len(list.Items), len(want), k)
			}
		}
		for _, it := range list.Items {
			if count[it.Key] > 1 {
				return fail("list: %s comes %d times", it.Key, count[it.Key])
			}
			if !slices.Contains(want, it.Key) {
				return fail("list: %s was not seeded in state %s", it.Key, state)
			}
		}
		return pass()
	})
}

func caseErrNotFound(ctx context.Context, e *env) outcome {
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		get, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpGet, Target: s.Target, Key: s.Missing})
		if err != nil {
			return fail("%v", err)
		}
		if get.Error == nil {
			return fail("get: want error kind %s, got no error", gungnir.TrackerErrorNotFound)
		}
		if get.Error.Kind != gungnir.TrackerErrorNotFound {
			return fail("get: want error kind %s, got %s", gungnir.TrackerErrorNotFound, get.Error.Kind)
		}
		return pass()
	})
}
