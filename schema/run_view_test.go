package schema

import (
	"encoding/json"
	"github.com/ouroboric-dev/gungnir"
	"reflect"
	"strings"
	"testing"
	"time"
)

// goodRunView is a run that holds every node state, a loop, a fanout with items and shells, two tasks with nodes, a
// waiting gate, a session with a loop and a name with no place.
const goodRunView = `{
  "run": {"id": "20261209-100000-abc123", "graph": "software", "graph_version": "1.0.0", "mode": "build",
    "status": "stopped", "state": "stopped", "lock": "free",
    "created": "2026-12-09T10:00:00Z", "updated": "2026-12-09T10:05:00.5+02:00",
    "started": "2026-12-09T10:00:01Z", "last_event": "2026-12-09T10:05:00Z",
    "time": {"ms": 299000}, "waiting_for_person": {"ms": 1000, "since": "2026-12-09T10:04:00Z"}, "stopped_time": {"ms": 0},
    "usage": {"in_tok": 10, "out_tok": 5, "cache_tok": 0, "turns": 2, "cost_usd": 0.5, "cost_estimated": true, "billed_usd": 0},
    "paused": {"node": "n-paused", "reason": "limit", "since": "2026-12-09T10:03:00Z"},
    "error": "boom", "position": 3,
    "current": {"id": "gate", "top": "gate", "body": "b", "task": "t1"}},
  "pack": {"name": "software", "version": "1.0.0", "dir": "/packs/software", "state": "changed", "error": "the version changed"},
  "nodes": [
    {"id": "n-todo", "state": "todo", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0},
    {"id": "n-running", "state": "running", "time": {"ms": 5, "since": "2026-12-09T10:05:00Z"},
     "first": "2026-12-09T10:01:00Z", "runs": [{"attempt": 1, "start": "2026-12-09T10:01:00Z", "time": {"ms": 5}, "result": "running"}],
     "rejections": 0, "returns": 1},
    {"id": "n-done", "state": "done", "time": {"ms": 5}, "last": "2026-12-09T10:02:00Z",
     "runs": [{"attempt": 0, "start": "2026-12-09T10:01:00Z", "time": {"ms": 5}, "result": "finished", "note": "ok"}], "rejections": 0, "returns": 0},
    {"id": "n-failed", "state": "failed", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0},
    {"id": "n-paused", "state": "paused", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0},
    {"id": "gate", "state": "waiting", "time": {"ms": 0, "since": "2026-12-09T10:04:00Z"},
     "runs": [{"attempt": 0, "start": "2026-12-09T10:04:00Z", "time": {"ms": 0}, "result": "waiting"}], "rejections": 2, "returns": 0},
    {"id": "n-skipped", "state": "skipped", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0},
    {"id": "n-interrupted", "state": "interrupted", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0},
    {"id": "build", "state": "running", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0,
     "loop": {"attempt": 2, "limit": 3, "phase": "implement", "open": 1, "passed": false, "gave_up": "limit"}},
    {"id": "fan", "state": "running", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0,
     "items": [{"id": "i1", "state": "done", "attempt": 1, "time": {"ms": 3}, "runs": [], "note": "fine"}],
     "shells": [{"name": "web", "note": "built"}]}
  ],
  "tasks": [
    {"id": "T1", "slug": "one", "title": "One", "leaf": "gungnir", "status": "doing", "time": {"ms": 4, "since": "2026-12-09T10:05:00Z"}, "step": "b",
     "nodes": [{"id": "b", "state": "running", "time": {"ms": 0}, "runs": [], "rejections": 0, "returns": 0}]},
    {"id": "T2", "slug": "two", "title": "Two", "leaf": "odin", "status": "blocked", "why": "stuck", "time": {"ms": 0}, "nodes": []}
  ],
  "task_counts": {"total": 2, "todo": 0, "doing": 1, "done": 0, "blocked": 1},
  "sessions": [{"name": "impl", "box": "build", "task": "one", "item": "i1", "role": "implementer", "attempt": 2,
     "since": "2026-12-09T10:05:00Z", "loop": {"attempt": 2, "limit": 3, "since": "2026-12-09T10:04:30Z"}}],
  "waiting": {"node": "gate", "box": "gate", "task": "one", "gate": "plan", "since": "2026-12-09T10:04:00Z",
     "file": "gates/plan.md", "text": "approve?", "error": ""},
  "unplaced": [{"name": "ghost", "count": 1, "lines": [{"seq": 4, "event": "node_started", "time": "2026-12-09T10:01:00Z"}]}],
  "ledger": {"lines": 9, "unreadable": 1, "first_unreadable": 9}
}`

// viewWith replaces one snippet of goodRunView, and fails the test if the snippet is not there.
func viewWith(t *testing.T, from, to string) string {
	t.Helper()
	if !strings.Contains(goodRunView, from) {
		t.Fatalf("goodRunView has no %q", from)
	}
	return strings.Replace(goodRunView, from, to, 1)
}

// settledRunView is goodRunView with no node running: the run waits at a gate, so Check refuses a running node.
var settledRunView = strings.ReplaceAll(goodRunView, `"state": "running"`, `"state": "done"`)

func TestRunViewSchema(t *testing.T) {
	if err := Validate(ContractRunView, []byte(goodRunView)); err != nil {
		t.Fatalf("Validate(good run view) = %v; want nil", err)
	}
	got, err := Decode[RunView](ContractRunView, []byte(settledRunView))
	if err != nil {
		t.Fatalf("Decode = %v", err)
	}
	if len(got.Nodes) != 10 || got.Nodes[9].Items[0].ID != "i1" || got.Waiting == nil || got.Sessions[0].Loop == nil || len(got.Tasks) != 2 {
		t.Fatalf("Decode lost structure: %+v", got)
	}
	out, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Decode[RunView](ContractRunView, out)
	if err != nil {
		t.Fatalf("Decode of the re-encoded view = %v", err)
	}
	if !reflect.DeepEqual(got, again) {
		t.Errorf("round trip changed the view:\n%+v\n%+v", got, again)
	}

	bad := map[string]string{
		"an unknown key":           viewWith(t, `"pack": {"name"`, `"extra": 1, "pack": {"name"`),
		"an unknown key in a node": viewWith(t, `"id": "n-todo",`, `"id": "n-todo", "x": 1,`),
		"a node state stalled":     viewWith(t, `"state": "todo"`, `"state": "stalled"`),
		"a time of ms -1":          viewWith(t, `"time": {"ms": 299000}`, `"time": {"ms": -1}`),
		"a since that is no date":  viewWith(t, `"since": "2026-12-09T10:04:00Z"},`, `"since": "yesterday"},`),
		"a date with no zone":      viewWith(t, `"created": "2026-12-09T10:00:00Z"`, `"created": "2026-12-09T10:00:00"`),
		"a run state of stalled":   viewWith(t, `"state": "stopped", "lock"`, `"state": "stalled", "lock"`),
		"a pack state of gone":     viewWith(t, `"state": "changed"`, `"state": "gone"`),
		"a run result of lost":     viewWith(t, `"result": "finished"`, `"result": "lost"`),
		"a loop phase of build":    viewWith(t, `"phase": "implement"`, `"phase": "build"`),
		"a missing ledger":         viewWith(t, `"ledger": {"lines": 9, "unreadable": 1, "first_unreadable": 9}`, `"x": 0`),
		"a task status of started": viewWith(t, `"status": "doing"`, `"status": "started"`),
		"a lock of maybe":          viewWith(t, `"lock": "free"`, `"lock": "maybe"`),
	}
	for name, doc := range bad {
		if err := Validate(ContractRunView, []byte(doc)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
}

func TestRunViewCheck(t *testing.T) {
	// the good view passes the rules.
	if _, err := Decode[RunView](ContractRunView, []byte(settledRunView)); err != nil {
		t.Fatalf("Decode(good) = %v", err)
	}
	noWaiting := goodRunView[:strings.Index(goodRunView, `"waiting": {`)] +
		goodRunView[strings.Index(goodRunView, `"unplaced"`):]
	running := strings.Replace(goodRunView, `"status": "stopped", "state": "stopped"`, `"status": "running", "state": "running"`, 1)
	refused := strings.Replace(goodRunView, `"state": "changed"`, `"state": "refused"`, 1)
	failedRun := strings.Replace(goodRunView, `"status": "stopped", "state": "stopped"`, `"status": "failed", "state": "failed"`, 1)
	failedNoWait := strings.Replace(noWaiting, `"status": "stopped", "state": "stopped"`, `"status": "failed", "state": "failed"`, 1)
	cases := []struct {
		name, doc, want string
	}{
		{"a stopped run with no waiting", noWaiting, "waits at"},
		{"a waiting gate in a running run", running, "waiting gate"},
		{"a waiting gate in a failed run", failedRun, "waiting gate"},
		{"a missing pack with nodes", strings.Replace(goodRunView, `"state": "changed"`, `"state": "missing"`, 1), "has nodes"},
		{"a refused pack with nodes", refused, "has nodes"},
		{"a running node in a failed run", failedNoWait, "is running"},
	}
	for _, c := range cases {
		_, err := Decode[RunView](ContractRunView, []byte(c.doc))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode = %v; want an error with %q", c.name, err, c.want)
		}
		// the schema alone accepts each: only Check refuses it.
		if err := Validate(ContractRunView, []byte(c.doc)); err != nil {
			t.Errorf("%s: Validate = %v; want nil, the rule is in Check", c.name, err)
		}
	}
	// a running node in an unknown run is fine; so is a running state with a running node and no waiting.
	ok := strings.Replace(noWaiting, `"status": "stopped", "state": "stopped"`, `"status": "running", "state": "unknown"`, 1)
	if _, err := Decode[RunView](ContractRunView, []byte(ok)); err != nil {
		t.Errorf("an unknown run with a running node: Decode = %v; want nil", err)
	}
	if err := (RunView{}).Check(); err != nil {
		t.Errorf("Check of an empty view = %v; want nil", err)
	}
}

const goodRunList = `{
  "project": "/work/demo",
  "runs": [
    {"id": "20261209-100000-abc123", "graph": "software", "graph_version": "1.0.0", "status": "running", "state": "running",
     "created": "2026-12-09T10:00:00Z", "updated": "2026-12-09T10:05:00Z", "live": true},
    {"id": "20261208-100000-def456", "graph": "software", "graph_version": "1.0.0", "status": "done", "state": "done",
     "created": "2026-12-08T10:00:00Z", "updated": "2026-12-08T11:00:00Z", "live": false},
    {"id": "notarun", "error": "not a run id"}
  ]
}`

func TestRunListSchema(t *testing.T) {
	if err := Validate(ContractRunList, []byte(goodRunList)); err != nil {
		t.Fatalf("Validate(good list) = %v; want nil", err)
	}
	got, err := Decode[RunList](ContractRunList, []byte(goodRunList))
	if err != nil {
		t.Fatalf("Decode = %v", err)
	}
	if len(got.Runs) != 3 || got.Runs[2].Error == "" || got.Runs[1].Live == nil || *got.Runs[1].Live {
		t.Fatalf("Decode lost structure: %+v", got)
	}
	out, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"live":false`) {
		t.Errorf("the re-encoded list lost live: false: %s", out)
	}
	again, err := Decode[RunList](ContractRunList, out)
	if err != nil {
		t.Fatalf("Decode of the re-encoded list = %v", err)
	}
	if !reflect.DeepEqual(got, again) {
		t.Errorf("round trip changed the list:\n%+v\n%+v", got, again)
	}

	bad := map[string]string{
		"an error and a status": strings.Replace(goodRunList, `{"id": "notarun", "error": "not a run id"}`, `{"id": "notarun", "error": "x", "status": "done"}`, 1),
		"an entry with no id":   strings.Replace(goodRunList, `{"id": "notarun", "error": "not a run id"}`, `{"error": "x"}`, 1),
		"a run with no live":    strings.Replace(goodRunList, `, "live": true`, ``, 1),
		"an unknown key":        strings.Replace(goodRunList, `"project"`, `"extra": 1, "project"`, 1),
		"a state of stalled":    strings.Replace(goodRunList, `"state": "done"`, `"state": "stalled"`, 1),
		"an updated of no date": strings.Replace(goodRunList, `"updated": "2026-12-08T11:00:00Z"`, `"updated": "later"`, 1),
	}
	for name, doc := range bad {
		if err := Validate(ContractRunList, []byte(doc)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
}

// emptyRunView is a view whose every required list is empty and not nil, with one node, one item, one task and one
// unplaced name so that the nested lists are reached too.
func emptyRunView() RunView {
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	return RunView{
		Run:   RunViewHead{ID: "r", Graph: "g", GraphVersion: "1", Mode: "build", Status: "done", State: "done", Lock: "free", Created: at, Updated: at},
		Pack:  RunViewPack{Name: "g", Version: "1", Dir: "/g", State: "same"},
		Nodes: []RunViewNode{{ID: "n", State: "done", Runs: []RunViewRun{}, Items: []RunViewItem{{ID: "i", State: "done", Runs: []RunViewRun{}}}}},
		Tasks: []RunViewTask{{ID: "T", Slug: "t", Title: "T", Leaf: "l", Status: "done", Nodes: []RunViewNode{}}},

		Sessions: []RunViewSession{},
		Unplaced: []RunViewUnplaced{{Name: "x", Count: 1, Lines: []RunViewLine{}}},
	}
}

// TestRunViewEmptyLists holds the rule that a builder gives an empty list, never nil, for every required list: a nil
// slice is written as null, and the schema refuses null.
func TestRunViewEmptyLists(t *testing.T) {
	encode := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if err := Validate(ContractRunView, []byte(encode(emptyRunView()))); err != nil {
		t.Errorf("a view with every list empty: Validate = %v; want nil", err)
	}
	if err := Validate(ContractRunView, []byte(encode(RunView{}))); err == nil {
		t.Error("a zero RunView: Validate = nil; want an error (nil lists are null)")
	}
	nils := map[string]func(v *RunView){
		"nodes":          func(v *RunView) { v.Nodes = nil },
		"tasks":          func(v *RunView) { v.Tasks = nil },
		"sessions":       func(v *RunView) { v.Sessions = nil },
		"unplaced":       func(v *RunView) { v.Unplaced = nil },
		"node runs":      func(v *RunView) { v.Nodes[0].Runs = nil },
		"item runs":      func(v *RunView) { v.Nodes[0].Items[0].Runs = nil },
		"task nodes":     func(v *RunView) { v.Tasks[0].Nodes = nil },
		"unplaced lines": func(v *RunView) { v.Unplaced[0].Lines = nil },
	}
	for name, nilIt := range nils {
		v := emptyRunView()
		nilIt(&v)
		if err := Validate(ContractRunView, []byte(encode(v))); err == nil {
			t.Errorf("a view with nil %s: Validate = nil; want an error", name)
		}
	}
}

func TestRunListEmptyLists(t *testing.T) {
	raw, _ := json.Marshal(RunList{Project: "/p", Runs: []RunListEntry{}})
	if err := Validate(ContractRunList, raw); err != nil {
		t.Errorf("a list with no runs: Validate = %v; want nil", err)
	}
	raw, _ = json.Marshal(RunList{Project: "/p"})
	if err := Validate(ContractRunList, raw); err == nil {
		t.Error("a list with nil runs: Validate = nil; want an error")
	}
}

// TestRunListEntryEmptyStrings: a run whose graph_version is empty still writes the key the schema requires.
func TestRunListEntryEmptyStrings(t *testing.T) {
	doc := strings.Replace(goodRunList, `"graph_version": "1.0.0", "status": "running"`, `"graph_version": "", "status": "running"`, 1)
	got, err := Decode[RunList](ContractRunList, []byte(doc))
	if err != nil {
		t.Fatalf("Decode(empty graph_version) = %v", err)
	}
	out, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(ContractRunList, out); err != nil {
		t.Errorf("the re-encoded list with an empty graph_version: Validate = %v; want nil (%s)", err, out)
	}
}

// TestRunViewUsage holds the optional usage of a run, a node, an item and a task (DD-T02).
func TestRunViewUsage(t *testing.T) {
	const u = `"usage": {"in_tok": 10, "out_tok": 5, "cache_tok": 1, "turns": 2, "compactions": 1, "cost_usd": 0.5, "cost_estimated": true, "billed_usd": 0.25, "sessions": 2, "local_sessions": 1}, `
	with := settledRunView
	for _, from := range []string{
		`"runs": [{"attempt": 1,`, // a run of a node
		`{"id": "n-todo",`,        // a node
		`{"id": "i1",`,            // an item
		`{"id": "T1",`,            // a task
	} {
		to := strings.Replace(from, "{", "{"+u, 1)
		if strings.HasPrefix(from, `"runs"`) {
			to = `"runs": [{` + u + `"attempt": 1,`
		}
		if !strings.Contains(with, from) {
			t.Fatalf("view has no %q", from)
		}
		with = strings.Replace(with, from, to, 1)
	}
	got, err := Decode[RunView](ContractRunView, []byte(with))
	if err != nil {
		t.Fatalf("Decode(view with usage) = %v; want nil", err)
	}
	if got.Nodes[1].Runs[0].Usage == nil || got.Nodes[0].Usage == nil || got.Nodes[9].Items[0].Usage == nil || got.Tasks[0].Usage == nil {
		t.Fatalf("usage lost: %+v", got)
	}
	if Validate(ContractRunView, []byte(strings.Replace(with, `"billed_usd": 0.25,`, `"billed_usd": 0.25, "cost_from_gateway": true,`, 1))) == nil {
		t.Error("a view that says where a cost came from passed: the ledger does not hold it")
	}
	if g := got.Tasks[0].Usage; g.Sessions != 2 || g.LocalSessions != 1 || g.Compactions != 1 || g.Turns != 2 {
		t.Errorf("task usage = %+v", g)
	}
	if got.Tasks[1].Usage != nil {
		t.Errorf("a task with no usage decoded one")
	}
	out, _ := json.Marshal(got.Tasks[1])
	if strings.Contains(string(out), "usage") {
		t.Errorf("a row with no usage wrote one: %s", out)
	}
	if _, err := Decode[RunView](ContractRunView, []byte(settledRunView)); err != nil {
		t.Errorf("a view with no usage = %v; want nil", err)
	}
	for _, neg := range []string{`"in_tok": -1`, `"turns": -1`, `"cost_usd": -0.5`, `"sessions": -1`, `"local_sessions": -1`, `"compactions": -1`} {
		key := neg[:strings.Index(neg, ":")]
		re := strings.Replace(with, `"usage": {"in_tok": 10`, `"usage": {"in_tok": 10`, 1)
		i := strings.Index(re, key+": ")
		j := strings.IndexAny(re[i:], ",}") + i
		doc := re[:i] + neg + re[j:]
		if err := Validate(ContractRunView, []byte(doc)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", neg)
		}
		if _, err := Decode[RunView](ContractRunView, []byte(doc)); err == nil {
			t.Errorf("%s: Decode = nil; want an error", neg)
		}
	}
	// Check refuses a negative figure that did not come through the schema.
	v := RunView{Tasks: []RunViewTask{{Usage: &RunViewUsage{Usage: gungnir.Usage{Turns: -1}}}}}
	if err := v.Check(); err == nil {
		t.Errorf("Check of a negative turns = nil; want an error")
	}
}

func TestRunViewAnswers(t *testing.T) {
	with := strings.Replace(settledRunView, `"unplaced"`, `"answers": [{"gate": "design", "verb": "approve", "state": "ended", "since": "2026-12-09T10:05:00Z", "text": "ygg: run r is locked"}], "unplaced"`, 1)
	got, err := Decode[RunView](ContractRunView, []byte(with))
	if err != nil {
		t.Fatalf("Decode(answers) = %v", err)
	}
	if len(got.Answers) != 1 || got.Answers[0].Gate != "design" || got.Answers[0].Verb != "approve" || got.Answers[0].State != "ended" {
		t.Fatalf("answers = %+v", got.Answers)
	}
	if _, err := Decode[RunView](ContractRunView, []byte(settledRunView)); err != nil {
		t.Fatalf("a view with no answers: %v", err)
	}
	out, _ := json.Marshal(RunView{})
	if strings.Contains(string(out), "answers") {
		t.Errorf("a view with no answers writes the key: %s", out)
	}
	bad := map[string]string{
		"a verb of delete":     strings.Replace(with, `"verb": "approve"`, `"verb": "delete"`, 1),
		"a state of stalled":   strings.Replace(with, `"state": "ended"`, `"state": "stalled"`, 1),
		"an unknown key":       strings.Replace(with, `"verb": "approve",`, `"verb": "approve", "x": 1,`, 1),
		"a missing gate":       strings.Replace(with, `"gate": "design", "verb"`, `"verb"`, 1),
		"answers that is null": strings.Replace(with, `"answers": [`, `"answers": null, "z": [`, 1),
	}
	for name, doc := range bad {
		if err := Validate(ContractRunView, []byte(doc)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
}

func TestTheViewTakesParts(t *testing.T) {
	view := func(parts string) string {
		return strings.Replace(settledRunView, `"unplaced"`, `"parts": [`+parts+`], "unplaced"`, 1)
	}
	const api, web, report = `{"repository": "repos/api", "state": "merged"}`,
		`{"repository": "repos/web", "state": "delivered", "merge_first": ["repos/api"]}`,
		`{"repository": "tools/report", "state": "waiting", "lines": ["merge ygg/1 of repos/api, then run: ygg run approve 1 part-done"]}`
	const lib, docs = `{"repository": "libs/x", "state": "building"}`, `{"repository": "docs", "state": "todo"}`
	got, err := Decode[RunView](ContractRunView, []byte(view(strings.Join([]string{api, web, report, lib, docs}, ","))))
	if err != nil {
		t.Fatalf("Decode(parts) = %v", err)
	}
	want := []RunViewPart{
		{Repository: "repos/api", State: PartMerged},
		{Repository: "repos/web", State: PartDelivered, MergeFirst: []string{"repos/api"}},
		{Repository: "tools/report", State: PartWaiting, Lines: []string{"merge ygg/1 of repos/api, then run: ygg run approve 1 part-done"}},
		{Repository: "libs/x", State: PartBuilding},
		{Repository: "docs", State: PartTodo},
	}
	if !reflect.DeepEqual(got.Parts, want) {
		t.Errorf("Parts = %+v, want %+v", got.Parts, want)
	}
	if out, _ := json.Marshal(RunView{}); strings.Contains(string(out), "parts") {
		t.Errorf("a view with no parts writes the key: %s", out)
	}

	for name, parts := range map[string]string{
		"a state of done":     `{"repository": "a", "state": "done"}`,
		"no state":            `{"repository": "a"}`,
		"no repository":       `{"state": "todo"}`,
		"an unknown key":      `{"repository": "a", "state": "todo", "x": 1}`,
		"an empty line":       `{"repository": "a", "state": "waiting", "lines": [""]}`,
		"a list with no part": ``,
		"lines with no line":  `{"repository": "a", "state": "waiting", "lines": []}`,
		"merge first of none": `{"repository": "a", "state": "delivered", "merge_first": []}`,
	} {
		if err := Validate(ContractRunView, []byte(view(parts))); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
	for name, c := range map[string]struct{ parts, want string }{
		"a repository twice":               {api + "," + api, "repos/api"},
		"a part that waits, with no line":  {`{"repository": "a", "state": "waiting"}`, "no line"},
		"lines on a part that does not":    {`{"repository": "a", "state": "todo", "lines": ["merge it"]}`, "not waiting"},
		"a merge first of no part":         {web, "repos/api"},
		"a merge first of the part itself": {`{"repository": "a", "state": "delivered", "merge_first": ["a"]}`, "itself"},
	} {
		if err := Validate(ContractRunView, []byte(view(c.parts))); err != nil {
			t.Errorf("%s: Validate = %v; want nil, the rule is in Check", name, err)
		}
		if _, err := Decode[RunView](ContractRunView, []byte(view(c.parts))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode = %v; want an error with %q", name, err, c.want)
		}
	}
}

// A part waits only while the run stands at the gate before it.
func TestAPartWaitsOnlyInAStoppedRun(t *testing.T) {
	for state, want := range map[string]bool{"stopped": true, "running": false, "done": false} {
		var v RunView
		v.Run.State = state
		v.Parts = []RunViewPart{{Repository: "a", State: PartWaiting, Lines: []string{"merge it"}}}
		if state == "stopped" {
			v.Waiting = &RunViewWaiting{Gate: "part-done"}
		}
		if err := v.Check(); (err == nil) != want || (err != nil && !strings.Contains(err.Error(), "waits")) {
			t.Errorf("a waiting part in a run that is %s: Check() = %v, want it taken: %v", state, err, want)
		}
		v.Parts = []RunViewPart{{Repository: "a", State: PartDelivered}}
		if err := v.Check(); err != nil {
			t.Errorf("a delivered part in a run that is %s: Check() = %v", state, err)
		}
	}
}

// TestRunListEntryDashboardFields holds the optional fields of RD-T02: only on the full branch.
func TestRunListEntryDashboardFields(t *testing.T) {
	full := `{"id": "r1", "graph": "software", "graph_version": "1", "status": "done", "state": "done",
     "created": "2026-12-08T10:00:00Z", "updated": "2026-12-08T11:00:00Z", "live": false`
	list := func(entry string) []byte { return []byte(`{"project": "/p", "runs": [` + entry + `]}`) }
	ok := map[string]string{
		"all four":      full + `, "product": "example-studio", "leaf": "tools/hello", "brief": "Say hello", "cost_usd": 0.5}`,
		"zero cost":     full + `, "cost_usd": 0}`,
		"an error only": `{"id": "x", "error": "the run's folder is gone"}`,
	}
	for name, e := range ok {
		if err := Validate(ContractRunList, list(e)); err != nil {
			t.Errorf("%s: Validate = %v; want nil", name, err)
		}
	}
	bad := map[string]string{
		"error with product": `{"id": "x", "error": "gone", "product": "p"}`,
		"error with cost":    `{"id": "x", "error": "gone", "cost_usd": 1}`,
		"negative cost":      full + `, "cost_usd": -1}`,
		"product not string": full + `, "product": 3}`,
	}
	for name, e := range bad {
		if err := Validate(ContractRunList, list(e)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
	got, err := Decode[RunList](ContractRunList, list(ok["all four"]))
	if err != nil {
		t.Fatal(err)
	}
	e := got.Runs[0]
	if e.Product == nil || *e.Product != "example-studio" || e.Leaf == nil || e.Brief == nil || e.CostUSD == nil || *e.CostUSD != 0.5 {
		t.Errorf("decoded entry = %+v", e)
	}
	raw, _ := json.Marshal(RunListEntry{ID: "x", Error: "gone"})
	if strings.Contains(string(raw), "product") || strings.Contains(string(raw), "cost_usd") {
		t.Errorf("an error entry wrote a dashboard field: %s", raw)
	}
}
