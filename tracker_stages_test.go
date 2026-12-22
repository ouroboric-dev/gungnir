package gungnir

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestTrackerStagesCheckRefusesFaults(t *testing.T) {
	cases := []struct {
		name string
		m    TrackerStages
		want []string
	}{
		{"state under two stages", TrackerStages{"ready": {"open"}, "triage": {"open"}}, []string{`"open"`, "ready", "triage"}},
		{"unknown stage", TrackerStages{"nope": {"open"}}, []string{"nope"}},
		{"stage with no states", TrackerStages{"ready": {}}, []string{"ready"}},
		{"empty state", TrackerStages{"ready": {"a", ""}}, []string{"ready", "empty"}},
		{"state twice", TrackerStages{"ready": {"a", "a"}}, []string{"ready", `"a"`}},
	}
	for _, c := range cases {
		err := c.m.Check()
		if err == nil {
			t.Fatalf("%s: no error", c.name)
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %q lacks %q", c.name, err, w)
			}
		}
	}
	if err := (TrackerStages{"ready": {"a", "b"}, "done": {"c"}}).Check(); err != nil {
		t.Fatalf("valid map: %v", err)
	}
}

func TestTrackerStagesState(t *testing.T) {
	m := TrackerStages{"done": {"closed:completed", "merged"}}
	if got, err := m.State(TrackerStageDone); got != "closed:completed" || err != nil {
		t.Fatalf("State(done) = %q, %v", got, err)
	}
	for _, s := range []TrackerStage{TrackerStageReady, "nope"} {
		if got, err := m.State(s); got != "" || err == nil {
			t.Errorf("State(%q) = %q, %v", s, got, err)
		}
	}
}

func TestTrackerStagesApplyKeepsEveryField(t *testing.T) {
	w := TrackerWireItem{
		Ref: "gh:1", Key: "a/b#1", Title: "T", Body: "B", State: "ygg:ready", URL: "https://example.test/1",
		Parent: "gh:0", DependsOn: []string{"gh:2"}, Priority: "high", Labels: []string{"x"}, Type: "bug",
		Approved: &TrackerApproval{},
	}
	got, err := (TrackerStages{"ready": {"ygg:ready"}}).Apply(w)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stage != TrackerStageReady || !reflect.DeepEqual(got.TrackerWireItem, w) {
		t.Fatalf("got %+v", got)
	}
}

func TestTrackerStagesApplyRefusesAnUnknownState(t *testing.T) {
	got, err := (TrackerStages{"ready": {"ygg:ready"}}).Apply(TrackerWireItem{Ref: "gh:1", State: "Ygg:Ready"})
	if !errors.Is(err, ErrTrackerUnknownState) || !strings.Contains(err.Error(), "Ygg:Ready") {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(got, TrackerItem{}) {
		t.Fatalf("got %+v, want zero item", got)
	}
}
