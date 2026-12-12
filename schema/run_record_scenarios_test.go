package schema

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// recordWith is the empty run's record with scenarios_not_run set to items, as JSON.
func recordWith(t *testing.T, items any) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(readFixture(t, "run-record-ok-empty-run.json"), &doc); err != nil {
		t.Fatal(err)
	}
	doc["scenarios_not_run"] = items
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestARecordListsTheScenariosThatNeverRan(t *testing.T) {
	if err := Validate(ContractRecord, readFixture(t, "run-record-ok-scenarios-not-run.json")); err != nil {
		t.Fatal(err)
	}
	for name, item := range map[string]map[string]any{
		"given up":    {"id": "S01", "reason": "given-up", "task": "notes-T002"},
		"not reached": {"id": "S120", "reason": "not-reached", "task": "notes-T010"},
	} {
		if err := Validate(ContractRecord, recordWith(t, []any{item})); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARecordRefusesAScenarioNotRunThatIsWrong(t *testing.T) {
	for name, c := range map[string]struct {
		item  map[string]any
		where string // the JSON pointer and the word the refusal must hold
		word  string
	}{
		"an id with no S":          {map[string]any{"id": "01", "reason": "given-up", "task": "notes-T002"}, "/scenarios_not_run/0/id", "S"},
		"an id written as its tag": {map[string]any{"id": "@S01", "reason": "given-up", "task": "notes-T002"}, "/scenarios_not_run/0/id", "S"},
		"an id too long":           {map[string]any{"id": "S" + strings.Repeat("1", 16), "reason": "given-up", "task": "notes-T002"}, "/scenarios_not_run/0/id", "16"},
		"an unknown reason":        {map[string]any{"id": "S01", "reason": "not-named", "task": "notes-T002"}, "/scenarios_not_run/0/reason", "given-up"},
		"given up with no task":    {map[string]any{"id": "S01", "reason": "given-up"}, "/scenarios_not_run/0", "task"},
		"not reached with no task": {map[string]any{"id": "S01", "reason": "not-reached"}, "/scenarios_not_run/0", "task"},
		"an empty task":            {map[string]any{"id": "S01", "reason": "given-up", "task": ""}, "/scenarios_not_run/0/task", "1"},
		"no reason":                {map[string]any{"id": "S01", "task": "notes-T002"}, "/scenarios_not_run/0", "reason"},
		"no id":                    {map[string]any{"reason": "given-up", "task": "notes-T002"}, "/scenarios_not_run/0", "id"},
		"an extra key":             {map[string]any{"id": "S01", "reason": "given-up", "task": "notes-T002", "why": "x"}, "/scenarios_not_run/0", "why"},
	} {
		err := Validate(ContractRecord, recordWith(t, []any{c.item}))
		if err == nil || !strings.Contains(err.Error(), c.where) || !strings.Contains(err.Error(), c.word) {
			t.Errorf("%s: Validate = %v, want a refusal at %s naming %q", name, err, c.where, c.word)
		}
	}
	if err := Validate(ContractRecord, recordWith(t, nil)); err == nil || !strings.Contains(err.Error(), "/scenarios_not_run") {
		t.Errorf("a null list: Validate = %v, want a refusal at /scenarios_not_run", err)
	}
}

// odinRecord stands for the field as Odin's record (metrics.Run) holds it: a pointer to the list, so that no list
// (a graph with no scenarios node) and an empty one (every scenario ran) stay apart.
type odinRecord struct {
	ScenariosNotRun *[]ScenarioNotRun `json:"scenarios_not_run,omitempty"`
}

func TestNoListAndAnEmptyListStayApart(t *testing.T) {
	for name, c := range map[string]struct {
		in   any // the field's value in the record; absent when nil
		want string
	}{
		"absent": {nil, `{}`},
		"empty":  {[]any{}, `{"scenarios_not_run":[]}`},
		"one":    {[]any{map[string]any{"id": "S03", "reason": "given-up", "task": "notes-T004"}}, `{"scenarios_not_run":[{"id":"S03","reason":"given-up","task":"notes-T004"}]}`},
	} {
		raw := readFixture(t, "run-record-ok-empty-run.json")
		if c.in != nil {
			raw = recordWith(t, c.in)
		}
		if err := Validate(ContractRecord, raw); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var r odinRecord
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		if (r.ScenariosNotRun == nil) != (c.in == nil) {
			t.Errorf("%s: read as %v", name, r.ScenariosNotRun)
		}
		out, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != c.want {
			t.Errorf("%s: written as %s, want %s", name, out, c.want)
		}
	}
}

func recordItemSchema(t *testing.T) map[string]any {
	t.Helper()
	record := readSchemaFile(t, "run-record.schema.json")
	item, ok := record["$defs"].(map[string]any)["scenario_not_run"].(map[string]any)
	if !ok {
		t.Fatal("run-record.schema.json has no $defs.scenario_not_run")
	}
	return item
}

// A record must not hold a scenario id that the scenarios reader, or a plan task's scenarios, could not.
func TestTheRecordsScenarioIDIsTheScenariosOwn(t *testing.T) {
	id := recordItemSchema(t)["properties"].(map[string]any)["id"].(map[string]any)
	pattern, _ := id["pattern"].(string)
	if got, want := "^@"+strings.TrimPrefix(pattern, "^"), scenarioIDTag.String(); got != want {
		t.Errorf("the record's id pattern %q, as a tag, is %q; the scenarios reader's id tag is %q", pattern, got, want)
	}
	plan := readSchemaFile(t, "plan.schema.json")
	planned := plan["$defs"].(map[string]any)["task"].(map[string]any)["properties"].(map[string]any)["scenarios"].(map[string]any)["items"].(map[string]any)
	for _, key := range []string{"type", "pattern", "maxLength"} {
		if !reflect.DeepEqual(id[key], planned[key]) {
			t.Errorf("the record's id %s = %v, a plan task's scenario %s = %v", key, id[key], key, planned[key])
		}
	}
}

func TestTheReasonsAreTheSchemasOwn(t *testing.T) {
	enum := recordItemSchema(t)["properties"].(map[string]any)["reason"].(map[string]any)["enum"].([]any)
	var got []string
	for _, e := range enum {
		got = append(got, e.(string))
	}
	want := []string{string(ScenarioGivenUp), string(ScenarioNotReached)}
	if !slices.Equal(got, want) {
		t.Errorf("the schema's reasons are %v, Go's %v", got, want)
	}
}
