package gungnir

import "testing"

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

// A sum says that its cost came from the gateway only when no part of the cost came from anywhere else.
func TestAUsageSaysThatItsCostCameFromTheGateway(t *testing.T) {
	gateway, program, none := Usage{CostUSD: 1, CostFromGateway: true}, Usage{CostUSD: 2}, Usage{InTok: 5}
	free := Usage{InTok: 5, CostFromGateway: true}
	for name, c := range map[string]struct {
		a, b Usage
		want bool
	}{
		"both":                             {gateway, gateway, true},
		"the first session of a run":       {Usage{}, gateway, true},
		"beside a session without a cost":  {gateway, none, true},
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
