package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

// recordWithResources is the empty run's record with resources_sha256 set to hash, or removed when hash is nil.
func recordWithResources(t *testing.T, hash any) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(readFixture(t, "run-record-ok-empty-run.json"), &doc); err != nil {
		t.Fatal(err)
	}
	if hash == nil {
		delete(doc, "resources_sha256")
	} else {
		doc["resources_sha256"] = hash
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestARecordMayHoldTheResourcesHash(t *testing.T) {
	if err := Validate(ContractRecord, recordWithResources(t, strings.Repeat("a1", 32))); err != nil {
		t.Errorf("with the hash: %v", err)
	}
	if err := Validate(ContractRecord, recordWithResources(t, nil)); err != nil {
		t.Errorf("without the hash: %v", err)
	}
}

func TestARecordRefusesABadResourcesHash(t *testing.T) {
	for name, hash := range map[string]string{
		"too short": "abc",
		"uppercase": strings.Repeat("A1", 32),
		"63 chars":  strings.Repeat("a", 63),
		"65 chars":  strings.Repeat("a", 65),
	} {
		if err := Validate(ContractRecord, recordWithResources(t, hash)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
