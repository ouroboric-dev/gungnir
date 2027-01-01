package gungnir

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUsageAddsWhatWasBilledAndKeepsItApartFromTheCost(t *testing.T) {
	a := Usage{CostUSD: 1.5, BilledUSD: 0.5, Turns: 2}
	b := Usage{CostUSD: 0.25, BilledUSD: 0.25, Turns: 1}
	got := a.Add(b)
	if got.CostUSD != 1.75 || got.BilledUSD != 0.75 || got.Turns != 3 {
		t.Errorf("Add() = %+v; want cost 1.75, billed 0.75, 3 turns", got)
	}
	if (Usage{CostUSD: 3}).BilledUSD != 0 {
		t.Error("a usage that says nothing of billing must not count its cost as billed")
	}
}

// A sum says that its cost came from the gateway only when that is so for each part that has tokens or a cost. A part
// with tokens and no cost has an unknown one, so the sum is not the gateway's.
func TestAUsageSaysThatItsCostCameFromTheGateway(t *testing.T) {
	gateway, program, none := Usage{CostUSD: 1, CostFromGateway: true}, Usage{CostUSD: 2}, Usage{InTok: 5}
	free := Usage{InTok: 5, CostFromGateway: true}
	for name, c := range map[string]struct {
		a, b Usage
		want bool
	}{
		"both":                             {gateway, gateway, true},
		"the first session of a run":       {Usage{}, gateway, true},
		"beside a session without a cost":  {gateway, none, false},
		"beside cached tokens alone":       {gateway, Usage{CacheTok: 5}, false},
		"beside an answer alone":           {gateway, Usage{OutTok: 5}, false},
		"beside a session that used none":  {gateway, Usage{Turns: 1}, true},
		"beside the program's own figure":  {gateway, program, false},
		"a free one beside such a figure":  {free, program, false},
		"a free one":                       {Usage{}, free, true},
		"neither":                          {program, program, false},
		"none has a cost and none says so": {none, none, false},
	} {
		if got := c.a.Add(c.b).CostFromGateway; got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if got := c.b.Add(c.a).CostFromGateway; got != c.want {
			t.Errorf("%s, the other way round: %v, want %v", name, got, c.want)
		}
	}
}

// An older ygg reads the spend journal strictly, so a usage that does not say it must not hold the key.
func TestAUsageWithoutTheMarkDoesNotWriteIt(t *testing.T) {
	for want, u := range map[bool]Usage{false: {CostUSD: 1}, true: {CostUSD: 1, CostFromGateway: true}} {
		line, err := json.Marshal(u)
		if err != nil || strings.Contains(string(line), "cost_from_gateway") != want {
			t.Errorf("%s, %v; want the key: %v", line, err, want)
		}
	}
}

// What a provider reported is no estimate because of another cost beside it, which nobody billed.
func TestTheBilledPartHasItsOwnMark(t *testing.T) {
	exact, estimate := Usage{CostUSD: 0.25, BilledUSD: 0.25}, Usage{CostUSD: 4, CostEstimated: true}
	billed := Usage{CostUSD: 1, CostEstimated: true, BilledUSD: 1, BilledEstimated: true}
	for name, c := range map[string]struct {
		sum          Usage
		cost, billed bool
	}{
		"beside an estimate that is not billed": {exact.Add(estimate), true, false},
		"beside one that is":                    {exact.Add(billed), true, true},
		"the other way round":                   {billed.Add(exact), true, true},
		"alone":                                 {exact.Add(exact), false, false},
	} {
		if c.sum.CostEstimated != c.cost || c.sum.BilledEstimated != c.billed {
			t.Errorf("%s: %+v; want the cost marked: %v, the billed part: %v", name, c.sum, c.cost, c.billed)
		}
	}
	for want, u := range map[bool]Usage{false: exact, true: billed} { // an older ygg reads the spend journal strictly
		line, err := json.Marshal(u)
		if err != nil || strings.Contains(string(line), "billed_estimated") != want {
			t.Errorf("%s, %v; want the key: %v", line, err, want)
		}
	}
}
