package trackertest

import (
	"context"
	"errors"
	"slices"

	"github.com/ouroboric-dev/gungnir"
)

// unmappedWord is the word the case puts on an item; it is no state.
const unmappedWord = "trackertest-not-a-state"

// caseUnmappedLabel puts a word that is not a state on an item and checks that the adapter still answers its state.
func caseUnmappedLabel(ctx context.Context, e *env) outcome {
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if len(s.Keys) == 0 || len(s.States) == 0 {
			return fail("seed: no item seeded")
		}
		ls, ok := e.cfg.Setup.(LabelSetup)
		if !ok {
			return skip("the setup cannot put a label that is not a state (no LabelSetup)")
		}
		key := s.Keys[0]
		if err := ls.Label(ctx, key, unmappedWord); err != nil {
			if errors.Is(err, ErrUnsupported) {
				return skip("the setup cannot put a label that is not a state (Label: unsupported)")
			}
			return fail("label: %v", err)
		}
		get, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpGet, Target: s.Target, Key: key})
		if err != nil {
			return fail("%v", err)
		}
		switch {
		case get.Error != nil:
			return fail("get: error %s", get.Error.Kind)
		case get.Item == nil:
			return fail("get: the answer has no item")
		case get.Item.Key != key:
			return fail("get: answered key %s, want %s", get.Item.Key, key)
		case get.Item.State != s.States[0]:
			return fail("get: state %s, want %s", get.Item.State, s.States[0])
		}
		list, err := runOne(ctx, e.cfg, e.st, s.Token, gungnir.TrackerRequest{Op: gungnir.TrackerOpList, Target: s.Target, States: []string{s.States[0]}})
		if err != nil {
			return fail("%v", err)
		}
		if list.Error != nil {
			return fail("list: error %s", list.Error.Kind)
		}
		if !slices.ContainsFunc(list.Items, func(it gungnir.TrackerWireItem) bool { return it.Key == key }) {
			return fail("list: %s missing from state %s", key, s.States[0])
		}
		return pass()
	})
}
