package schema

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

func TestValidateTrackerStagesAcceptsAMapAndEmpty(t *testing.T) {
	for _, s := range []string{
		`{"triage":["open"],"ready":["ygg:ready"],"done":["closed:completed"],"dropped":["closed:not_planned"]}`,
		`{}`,
	} {
		if err := ValidateTrackerStages([]byte(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestValidateTrackerStagesRefusesAnUnknownStage(t *testing.T) {
	for name, s := range map[string]string{
		"unknown key":     `{"blocked":["open"]}`,
		"capitalised key": `{"Ready":["open"]}`,
		"empty list":      `{"ready":[]}`,
		"empty state":     `{"ready":[""]}`,
		"state twice":     `{"ready":["a","a"]}`,
		"not an array":    `{"ready":"open"}`,
		"not strings":     `{"ready":[1]}`,
		"not an object":   `["open"]`,
	} {
		t.Run(name, func(t *testing.T) {
			var ve *ValidationError
			if err := ValidateTrackerStages([]byte(s)); !errors.As(err, &ve) {
				t.Fatalf("want a *ValidationError, got %v", err)
			}
			var m gungnir.TrackerStages
			if json.Unmarshal([]byte(s), &m) != nil {
				return // not decodable: Check never sees it
			}
			if err := m.Check(); err == nil {
				t.Errorf("Check accepts %s", s)
			}
		})
	}
}

func TestTrackerStagesCheckRefusesAStateUnderTwoStages(t *testing.T) {
	s := `{"ready":["open"],"triage":["open"]}`
	if err := ValidateTrackerStages([]byte(s)); err != nil {
		t.Fatal(err)
	}
	var m gungnir.TrackerStages
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	if err := m.Check(); err == nil {
		t.Fatal("Check accepts a state under two stages")
	}
}
