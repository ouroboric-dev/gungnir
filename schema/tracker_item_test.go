package schema

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

const validTrackerJSON = `{"ref":"gh:1234567","key":"acme/shop#12","title":"Add login","body":"Users sign in with email.","state":"open","stage":"triage"}`

func trackerWith(t *testing.T, edit func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(validTrackerJSON), &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantRefused(t *testing.T, data []byte) {
	t.Helper()
	err := ValidateTrackerItem(data)
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a *ValidationError for %s, got %v", data, err)
	}
}

func TestValidateTrackerItemAcceptsTheValidItem(t *testing.T) {
	if err := ValidateTrackerItem([]byte(validTrackerJSON)); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTrackerItemRefusesAMissingField(t *testing.T) {
	for _, f := range []string{"ref", "key", "title", "body", "state", "stage"} {
		t.Run(f, func(t *testing.T) {
			data := trackerWith(t, func(m map[string]any) { delete(m, f) })
			wantRefused(t, data)
			var item gungnir.TrackerItem
			if err := json.Unmarshal(data, &item); err != nil {
				t.Fatal(err)
			}
			if f == "body" {
				if err := item.Check(); err != nil {
					t.Fatalf("a missing body reads as empty and is allowed: %v", err)
				}
				return
			}
			if err := item.Check(); err == nil {
				t.Fatalf("Check accepted an item without %s", f)
			}
		})
	}
}

func TestValidateTrackerItemRefusesAnUnknownField(t *testing.T) {
	wantRefused(t, trackerWith(t, func(m map[string]any) { m["extra"] = "x" }))
}

func TestValidateTrackerItemStages(t *testing.T) {
	for _, s := range []string{"Ready", "in-progress", ""} {
		wantRefused(t, trackerWith(t, func(m map[string]any) { m["stage"] = s }))
	}
	for _, s := range gungnir.AllTrackerStages() {
		if err := ValidateTrackerItem(trackerWith(t, func(m map[string]any) { m["stage"] = string(s) })); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func TestValidateTrackerItemRefusesATitleWithALineBreak(t *testing.T) {
	wantRefused(t, trackerWith(t, func(m map[string]any) { m["title"] = "Add\nlogin" }))
	wantRefused(t, trackerWith(t, func(m map[string]any) { m["title"] = "Add\rlogin" }))
	wantRefused(t, trackerWith(t, func(m map[string]any) { m["title"] = "" }))
}

func TestValidateTrackerItemApproved(t *testing.T) {
	with := func(a map[string]any) []byte {
		return trackerWith(t, func(m map[string]any) { m["approved"] = a })
	}
	wantRefused(t, with(map[string]any{"at": "2026-12-22T10:30:00Z"}))
	wantRefused(t, with(map[string]any{"by": "sam"}))
	wantRefused(t, with(map[string]any{"by": "", "at": "2026-12-22T10:30:00Z"}))
	wantRefused(t, with(map[string]any{"by": "sam", "at": "2026-12-22"}))
	wantRefused(t, with(map[string]any{"by": "sam", "at": "yesterday"}))
	wantRefused(t, with(map[string]any{"by": "sam", "at": "2026-12-22T10:30:00Z", "x": 1}))
	if err := ValidateTrackerItem(with(map[string]any{"by": "sam", "at": "2026-12-22T10:30:00Z"})); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTrackerItemAcceptsTrackerWords(t *testing.T) {
	data := trackerWith(t, func(m map[string]any) {
		m["state"] = "closed:not_planned"
		m["priority"] = "P1"
		m["labels"] = []string{"ygg:ready", "Bug"}
		m["type"] = "Epic"
	})
	if err := ValidateTrackerItem(data); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "null") {
		t.Fatal("bad fixture")
	}
}
