package schema

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

const trackerHead = "owner: acme\nvisibility: private\n"

const trackerStagesLine = `  stages: {triage: [open], ready: ["ygg:ready"], done: ["closed:completed"], dropped: ["closed:not_planned"]}` + "\n"

func trackerFile(typ, moves string) string {
	return trackerHead + "tracker:\n  type: " + typ + "\n" + trackerStagesLine + moves
}

func TestParseUmbrellaTracker(t *testing.T) {
	u, err := ParseUmbrella("umbrella.yaml", []byte(trackerFile("github", "  moves: false\n")))
	if err != nil {
		t.Fatalf("ParseUmbrella() = %v", err)
	}
	if u.Tracker == nil || u.Tracker.Type != "github" || u.Tracker.Moves {
		t.Fatalf("Tracker = %+v", u.Tracker)
	}
	want := map[string]string{"triage": "open", "ready": "ygg:ready", "done": "closed:completed", "dropped": "closed:not_planned"}
	for stage, state := range want {
		got := u.Tracker.Stages[gungnir.TrackerStage(stage)]
		if !reflect.DeepEqual(got, []string{state}) {
			t.Errorf("Stages[%s] = %v, want [%s]", stage, got, state)
		}
	}

	t.Run("moves true", func(t *testing.T) {
		u, err := ParseUmbrella("umbrella.yaml", []byte(trackerFile("github", "  moves: true\n")))
		if err != nil || !u.Tracker.Moves {
			t.Errorf("err = %v, Tracker = %+v", err, u.Tracker)
		}
	})
	t.Run("no moves", func(t *testing.T) {
		u, err := ParseUmbrella("umbrella.yaml", []byte(trackerFile("github", "")))
		if err != nil || u.Tracker.Moves {
			t.Errorf("err = %v, Tracker = %+v", err, u.Tracker)
		}
	})
	for _, typ := range []string{"gitlab", "acme-jira"} {
		t.Run("type "+typ, func(t *testing.T) {
			u, err := ParseUmbrella("umbrella.yaml", []byte(trackerFile(typ, "")))
			if err != nil || u.Tracker.Type != typ {
				t.Errorf("err = %v, Tracker = %+v", err, u.Tracker)
			}
		})
	}
	t.Run("with root", func(t *testing.T) {
		if _, err := ParseUmbrella("umbrella.yaml", []byte("root: true\n"+trackerFile("github", ""))); err != nil {
			t.Error(err)
		}
	})
	t.Run("without root", func(t *testing.T) {
		if _, err := ParseUmbrella("umbrella.yaml", []byte(trackerFile("github", ""))); err != nil {
			t.Error(err)
		}
	})
	t.Run("no tracker block", func(t *testing.T) {
		u, err := ParseUmbrella("umbrella.yaml", []byte(trackerHead))
		if err != nil || u.Tracker != nil {
			t.Errorf("err = %v, Tracker = %+v", err, u.Tracker)
		}
	})
}

func TestParseUmbrellaRefusesABadTracker(t *testing.T) {
	cases := []struct{ name, block, also string }{
		{"no type", "  stages: {ready: [a]}\n", ""},
		{"empty type", "  type: \"\"\n  stages: {ready: [a]}\n", ""},
		{"no stages", "  type: github\n", ""},
		{"token_env", "  type: github\n  stages: {ready: [a]}\n  token_env: X\n", ""},
		{"command", "  type: github\n  stages: {ready: [a]}\n  command: X\n", ""},
		{"url", "  type: github\n  stages: {ready: [a]}\n  url: X\n", ""},
		{"unknown stage", "  type: github\n  stages: {in-progress: [open]}\n", ""},
		{"no states", "  type: github\n  stages: {ready: []}\n", ""},
		{"empty state", "  type: github\n  stages: {ready: [\"\"]}\n", ""},
		{"state twice", "  type: github\n  stages: {ready: [a, a]}\n", ""},
		{"state under two stages", "  type: github\n  stages: {triage: [open], ready: [open]}\n",
			`the state "open" is listed under both triage and ready`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseUmbrella("umbrella.yaml", []byte(trackerHead+"tracker:\n"+c.block))
			if err == nil {
				t.Fatal("ParseUmbrella() = nil, want an error")
			}
			if !strings.Contains(err.Error(), "umbrella.yaml") {
				t.Errorf("error %q does not name the file", err)
			}
			if !strings.Contains(err.Error(), c.also) {
				t.Errorf("error %q lacks %q", err, c.also)
			}
		})
	}
}

func TestUmbrellaTrackerRoundTrips(t *testing.T) {
	dir := t.TempDir()
	u := &Umbrella{Owner: "acme", Visibility: gungnir.VisibilityPrivate, Tracker: &UmbrellaTracker{
		Type:   "github",
		Stages: gungnir.TrackerStages{"ready": {"ygg:ready"}, "done": {"closed:completed", "closed"}},
		Moves:  true,
	}}
	if err := u.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := LoadUmbrella(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Tracker, u.Tracker) {
		t.Errorf("Tracker = %+v, want %+v", got.Tracker, u.Tracker)
	}

	dir = t.TempDir()
	if err := (&Umbrella{Owner: "acme", Visibility: gungnir.VisibilityPrivate}).Save(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, UmbrellaFile))
	if err != nil {
		t.Fatal(err)
	}
	want := "# The instance tree: this umbrella and its child nodes (spec §3.1). Odin writes this file.\nowner: acme\nvisibility: private\n"
	if string(b) != want {
		t.Errorf("file = %q, want %q", b, want)
	}
}
