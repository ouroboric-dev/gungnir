package gungnir

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func validTrackerItem() TrackerItem {
	return TrackerItem{
		TrackerWireItem: TrackerWireItem{
			Ref: "gh:1234567", Key: "acme/shop#12", Title: "Add login",
			Body: "Users sign in with email.", State: "open",
		},
		Stage: TrackerStageTriage,
	}
}

func TestAllTrackerStagesInOrder(t *testing.T) {
	want := []string{"triage", "ready", "active", "review", "done", "dropped"}
	var got []string
	for _, s := range AllTrackerStages() {
		got = append(got, string(s))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("stages = %v, want %v", got, want)
	}
	b, err := json.Marshal(AllTrackerStages())
	if err != nil || string(b) != `["triage","ready","active","review","done","dropped"]` {
		t.Fatalf("json = %s, %v", b, err)
	}
	AllTrackerStages()[0] = "x"
	if AllTrackerStages()[0] != TrackerStageTriage {
		t.Fatal("slice is shared")
	}
}

func TestTrackerItemCheckRefusesAMissingField(t *testing.T) {
	if err := validTrackerItem().Check(); err != nil {
		t.Fatalf("valid item: %v", err)
	}
	cases := map[string]func(*TrackerItem){
		"ref":   func(i *TrackerItem) { i.Ref = "" },
		"key":   func(i *TrackerItem) { i.Key = "" },
		"title": func(i *TrackerItem) { i.Title = "" },
		"state": func(i *TrackerItem) { i.State = "" },
		"stage": func(i *TrackerItem) { i.Stage = "" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			i := validTrackerItem()
			mutate(&i)
			err := i.Check()
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v, want one naming %q", err, name)
			}
		})
	}
	i := validTrackerItem()
	i.Body = ""
	if err := i.Check(); err != nil {
		t.Fatalf("empty body: %v", err)
	}
}

func TestTrackerItemCheckRefusesBadValues(t *testing.T) {
	cases := map[string]struct {
		mutate func(*TrackerItem)
		field  string
	}{
		"Ready":         {func(i *TrackerItem) { i.Stage = "Ready" }, "stage"},
		"in-progress":   {func(i *TrackerItem) { i.Stage = "in-progress" }, "stage"},
		"nul":           {func(i *TrackerItem) { i.Title = "a\x00b" }, "title"},
		"lf":            {func(i *TrackerItem) { i.Title = "a\nb" }, "title"},
		"cr":            {func(i *TrackerItem) { i.Title = "a\rb" }, "title"},
		"empty by":      {func(i *TrackerItem) { i.Approved = &TrackerApproval{At: "2026-12-22T10:30:00Z"} }, "approved"},
		"date only":     {func(i *TrackerItem) { i.Approved = &TrackerApproval{By: "x", At: "2026-12-22"} }, "approved"},
		"yesterday":     {func(i *TrackerItem) { i.Approved = &TrackerApproval{By: "x", At: "yesterday"} }, "approved"},
		"empty dep":     {func(i *TrackerItem) { i.DependsOn = []string{"a", ""} }, "depends_on"},
		"empty blocker": {func(i *TrackerItem) { i.BlockedBy = []string{"a", ""} }, "blocked_by"},
		"empty label":   {func(i *TrackerItem) { i.Labels = []string{""} }, "labels"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			i := validTrackerItem()
			c.mutate(&i)
			err := i.Check()
			if err == nil || !strings.Contains(err.Error(), c.field) {
				t.Fatalf("err = %v, want one naming %q", err, c.field)
			}
		})
	}
	i := validTrackerItem()
	i.Approved = &TrackerApproval{By: "alice", At: "2026-12-22T10:30:00Z"}
	i.Body = "line\r\nline"
	if err := i.Check(); err != nil {
		t.Fatalf("good approval: %v", err)
	}
}

func TestTrackerWireItemHasNoStage(t *testing.T) {
	dec := json.NewDecoder(strings.NewReader(`{"ref":"r","key":"k","title":"t","body":"","state":"open","stage":"ready"}`))
	dec.DisallowUnknownFields()
	var w TrackerWireItem
	if err := dec.Decode(&w); err == nil {
		t.Fatal("stage accepted")
	}
	w = validTrackerItem().TrackerWireItem
	if err := w.Check(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*TrackerWireItem){
		"ref":   func(w *TrackerWireItem) { w.Ref = "" },
		"key":   func(w *TrackerWireItem) { w.Key = "" },
		"title": func(w *TrackerWireItem) { w.Title = "a\nb" },
		"state": func(w *TrackerWireItem) { w.State = "" },
	} {
		v := validTrackerItem().TrackerWireItem
		mutate(&v)
		if err := v.Check(); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestTrackerItemKeepsTrackerWordsThroughJSON(t *testing.T) {
	i := validTrackerItem()
	i.State, i.Priority, i.Labels, i.Type = "closed:not_planned", "P1", []string{"ygg:ready", "Bug"}, "Epic"
	if err := i.Check(); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(i)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"stage":"triage"`)) || !bytes.Contains(b, []byte(`"ref":"gh:1234567"`)) {
		t.Fatalf("not flattened: %s", b)
	}
	var back TrackerItem
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(i, back) {
		t.Fatalf("got %+v, want %+v", back, i)
	}
}

func TestTrackerWireItemBlockedByJSONRoundTrip(t *testing.T) {
	i := validTrackerItem()
	i.BlockedBy = []string{"ou-e7q.1", "ou-e7q.2"}
	if err := i.Check(); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(i)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"blocked_by":["ou-e7q.1","ou-e7q.2"]`)) {
		t.Fatalf("blocked_by not written: %s", b)
	}
	var back TrackerItem
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(i, back) {
		t.Fatalf("got %+v, want %+v", back, i)
	}
	// Empty BlockedBy is omitted, as with DependsOn.
	plain, err := json.Marshal(validTrackerItem())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(plain, []byte("blocked_by")) {
		t.Fatalf("empty blocked_by written: %s", plain)
	}
}

func TestTrackerRevisionIsPinned(t *testing.T) {
	const want = "sha256:b8f61e994080ab78b20d40b43f3a16bbf76333728f36d35549eadec819bcc194"
	if got := TrackerRevision("Add login", "Users sign in with email."); got != want {
		t.Errorf("TrackerRevision = %q, want %q", got, want)
	}

	a := TrackerItem{
		TrackerWireItem: TrackerWireItem{Title: "T", Body: "B"},
	}
	b := TrackerItem{
		TrackerWireItem: TrackerWireItem{
			Ref: "r", Key: "k", Title: "T", Body: "B", State: "open", URL: "u", Parent: "p",
			DependsOn: []string{"x"}, Priority: "high", Labels: []string{"l"}, Type: "bug",
			Approved: &TrackerApproval{By: "a", At: "2026-12-22T10:30:00Z"},
		},
		Stage: TrackerStageDone,
	}
	if a.Revision() != b.Revision() || a.Revision() != TrackerRevision("T", "B") {
		t.Error("revision depends on a field other than title and body")
	}
	if a.Revision() == (TrackerItem{TrackerWireItem: TrackerWireItem{Title: "T2", Body: "B"}}).Revision() {
		t.Error("changed title gave the same revision")
	}
	if a.Revision() == (TrackerItem{TrackerWireItem: TrackerWireItem{Title: "T", Body: "B2"}}).Revision() {
		t.Error("changed body gave the same revision")
	}

	base := TrackerRevision("Add login", "x")
	for _, s := range [][2]string{
		{"Add", " login\nx"}, {"Add ", "login\nx"}, {"Add login\n", "x"}, {"", "Add login\x00x"},
	} {
		if TrackerRevision(s[0], s[1]) == base {
			t.Errorf("split %q collides", s)
		}
	}
	if TrackerRevision("t", "a\r\nb") == TrackerRevision("t", "a\nb") {
		t.Error("line endings were normalised")
	}
}
