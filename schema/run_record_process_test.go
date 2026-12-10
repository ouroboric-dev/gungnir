package schema

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func readSchemaFile(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return doc
}

// The record's process is a copy of the fields of ygg.process/v1 (no cross-file reference): the copy must not drift.
func TestTheRecordsProcessIsTheProcessSchemasFields(t *testing.T) {
	record := readSchemaFile(t, "run-record.schema.json")
	process := readSchemaFile(t, "process.schema.json")
	held := record["properties"].(map[string]any)["process"].(map[string]any)
	fields := []string{"graph", "version", "fingerprint", "local", "parts", "params"}
	if got := held["required"]; !reflect.DeepEqual(got, []any{"graph", "version", "fingerprint", "local", "parts", "params"}) {
		t.Errorf("required = %v", got)
	}
	if held["additionalProperties"] != false {
		t.Error("the record's process takes extra fields")
	}
	props := held["properties"].(map[string]any)
	if len(props) != len(fields) {
		t.Errorf("the record's process has %d fields, want %d", len(props), len(fields))
	}
	for _, f := range fields {
		if !reflect.DeepEqual(props[f], process["properties"].(map[string]any)[f]) {
			t.Errorf("process.%s differs from process.schema.json", f)
		}
	}
	if !reflect.DeepEqual(record["$defs"].(map[string]any)["sha256"], process["$defs"].(map[string]any)["sha256"]) {
		t.Error("$defs.sha256 differs from process.schema.json")
	}
}

func TestARecordWithoutAProcessIsAsValidAsBefore(t *testing.T) {
	for _, name := range []string{"run-record-ok-empty-run.json", "run-record-ok-metrics.json"} {
		raw := readFixture(t, name)
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if _, has := doc["process"]; has {
			t.Fatalf("%s holds a process", name)
		}
		if err := Validate(ContractRecord, raw); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARecordsProcessTakesNoExtraField(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(readFixture(t, "run-record-ok-process.json"), &doc); err != nil {
		t.Fatal(err)
	}
	doc["process"].(map[string]any)["surprise"] = 1
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(ContractRecord, raw); err == nil || !strings.Contains(err.Error(), "/process") || !strings.Contains(err.Error(), "surprise") {
		t.Errorf("Validate = %v, want a refusal at /process naming surprise", err)
	}
}
