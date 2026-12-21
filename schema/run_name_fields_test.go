package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

func nameRecord(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(readFixture(t, "run-record-ok-empty-run.json"), &doc); err != nil {
		t.Fatal(err)
	}
	for k, v := range fields {
		doc[k] = v
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func nameList(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	entry := map[string]any{
		"id": "20261221-045707-e2d84b", "graph": "software", "graph_version": "1.0.0", "status": "running", "state": "running",
		"created": "2026-12-21T04:57:07Z", "updated": "2026-12-21T04:58:07Z", "live": false,
	}
	for k, v := range fields {
		entry[k] = v
	}
	raw, err := json.Marshal(map[string]any{"project": "p", "runs": []any{entry}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRunNameFields(t *testing.T) {
	names := map[string]any{"reference": "T-12", "title": "Add a flag", "name": "add-a-flag"}
	t.Run("record accepts the strings", func(t *testing.T) {
		if err := Validate(ContractRecord, nameRecord(t, names)); err != nil {
			t.Error(err)
		}
	})
	t.Run("record without them is valid and keeps its version", func(t *testing.T) {
		if err := Validate(ContractRecord, nameRecord(t, nil)); err != nil {
			t.Error(err)
		}
		if ContractRecord != "ygg.run-record/v1" {
			t.Errorf("contract = %s", ContractRecord)
		}
	})
	t.Run("list entry accepts the strings", func(t *testing.T) {
		if err := Validate(ContractRunList, nameList(t, names)); err != nil {
			t.Error(err)
		}
	})
	t.Run("list entry without them is valid", func(t *testing.T) {
		if err := Validate(ContractRunList, nameList(t, nil)); err != nil {
			t.Error(err)
		}
	})
	t.Run("list entry refuses a name over 120 characters", func(t *testing.T) {
		if err := Validate(ContractRunList, nameList(t, map[string]any{"name": strings.Repeat("a", 121)})); err == nil {
			t.Error("accepted")
		}
	})
	for _, f := range []string{"reference", "title", "name"} {
		for _, v := range []any{1, true, []any{"a"}, map[string]any{}} {
			if err := Validate(ContractRecord, nameRecord(t, map[string]any{f: v})); err == nil {
				t.Errorf("record accepts %s = %v", f, v)
			}
			if err := Validate(ContractRunList, nameList(t, map[string]any{f: v})); err == nil {
				t.Errorf("list accepts %s = %v", f, v)
			}
		}
	}
	t.Run("entry marshals the fields when set and omits them when nil", func(t *testing.T) {
		r, ti, n := "T-12", "Add a flag", "add-a-flag"
		raw, err := json.Marshal(RunListEntry{ID: "x", Reference: &r, Title: &ti, Name: &n})
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		_ = json.Unmarshal(raw, &got)
		if got["reference"] != r || got["title"] != ti || got["name"] != n {
			t.Errorf("marshalled %s", raw)
		}
		raw, _ = json.Marshal(RunListEntry{ID: "x"})
		for _, k := range []string{"reference", "title", "name"} {
			if strings.Contains(string(raw), k) {
				t.Errorf("%s not omitted: %s", k, raw)
			}
		}
	})
}
