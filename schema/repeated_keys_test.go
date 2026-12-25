package schema

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// repeatFirst returns the document with the first key of its first object given twice, with the same value, and the key.
func repeatFirst(t *testing.T, doc []byte) (string, string) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(doc)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("the document is no object: %v, %v", tok, err)
	}
	key, err := dec.Token()
	if err != nil {
		t.Fatal(err)
	}
	var value json.RawMessage
	if err := dec.Decode(&value); err != nil {
		t.Fatal(err)
	}
	name, _ := json.Marshal(key)
	open := strings.Index(string(doc), "{") + 1
	return string(doc[:open]) + string(name) + ":" + string(value) + "," + string(doc[open:]), key.(string)
}

// Every document that a contract accepts is refused once a key is repeated in it, by the validator too: what a
// validator accepts is decoded by its caller, whose reader may take the other value.
func TestEveryContractRefusesARepeatedKey(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("testdata", "contracts", "*-ok*.json"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, name := range names {
		kind, _, _ := strings.Cut(filepath.Base(name), "-ok")
		if kind == "reuse" {
			kind = "reuse-review"
		}
		c := Contract("ygg." + kind + "/v1")
		if _, ok := c.SchemaFile(); !ok {
			t.Errorf("%s: no contract %s", name, c)
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(c, data); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		doc, key := repeatFirst(t, data)
		wantRepeated(t, filepath.Base(name), Validate(c, []byte(doc)), "/"+key, key)
	}
}

// wantRepeated checks that err is a *ValidationError that gives the pointer and the name of the repeated key.
func wantRepeated(t *testing.T, name string, err error, at, key string) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Errors) != 1 || ve.Errors[0] != at+": key "+key+" appears twice in one object" {
		t.Errorf("%s: %v; want the one error that %s repeats the key %s", name, err, at, key)
	}
}

func TestDecodeRefusesARepeatedKey(t *testing.T) {
	const plain = `{"decisions": [{"id": "a", "text": "b"}]}`
	if _, err := Decode[Decisions](ContractDecisions, []byte(plain)); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ doc, at, key string }{
		"at the top":   {`{"decisions": [{"id": "x", "text": "y"}], "decisions": [{"id": "a", "text": "b"}]}`, "/decisions", "decisions"},
		"in a list":    {`{"decisions": [{"id": "a", "text": "c", "text": "b"}]}`, "/decisions/0/text", "text"},
		"with escapes": {`{"decisions": [{"id": "a", "te\u0078t": "c", "text": "b"}]}`, "/decisions/0/text", "text"},
	} {
		_, err := Decode[Decisions](ContractDecisions, []byte(c.doc))
		wantRepeated(t, name, err, c.at, c.key)
		_, err = DecodeAnswer[Decisions](ContractDecisions, []byte("```json\n"+c.doc+"\n```"))
		wantRepeated(t, name+", as an answer", err, c.at, c.key)
	}
}

func TestTheOtherReadersRefuseARepeatedKey(t *testing.T) {
	line, err := json.Marshal(event(gungnir.EventConformanceChecked))
	if err != nil {
		t.Fatal(err)
	}
	doc, key := repeatFirst(t, line)
	if err := ValidateEvent([]byte(doc)); err == nil || !strings.Contains(err.Error(), "key "+key+" appears twice") {
		t.Errorf("ValidateEvent() = %v; want a refusal that names %s", err, key)
	}
	finding := `{"id":"r-1","source":"spec","severity":"minor","severity":"blocker","location":"a.js:3","claim":"x","status":"open"}`
	if _, err := ParseFinding([]byte(finding)); err == nil || !strings.Contains(err.Error(), "key severity appears twice") {
		t.Errorf("ParseFinding() = %v; want a refusal that names severity", err)
	}
	wantRepeated(t, "a tracker request", ValidateTrackerRequest([]byte(`{"op": "a", "op": "b"}`)), "/op", "op")
	wantRepeated(t, "a tracker answer", ValidateTrackerAnswer([]byte(`{"op": "a", "op": "b"}`)), "/op", "op")
}

// The way through the judged document keeps each number as it was written and each character of a text.
func TestDecodeKeepsNumbersAndText(t *testing.T) {
	doc := `{"check":"test","passed":true,"exit_code":0,"timed_out":false,"duration_ms":9007199254740993,"failures":[]}`
	c, err := Decode[CheckResult](ContractCheck, []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if c.DurationMS != 9007199254740993 {
		t.Errorf("duration_ms = %d, want 9007199254740993", c.DurationMS)
	}
	const text = "<b> & \u2028 \"é\" \\ 😀"
	raw, _ := json.Marshal(Decisions{Decisions: []Decision{{ID: "a", Text: text}}})
	d, err := Decode[Decisions](ContractDecisions, raw)
	if err != nil || d.Decisions[0].Text != text {
		t.Errorf("text = %+v, %v; want %q", d, err, text)
	}
	var v struct {
		A json.Number     `json:"a"`
		B json.Number     `json:"b"`
		C json.RawMessage `json:"c"`
	}
	judged, err := readJSON([]byte(`{"a": 0.1000000000000000055511151231257827, "b": 1E+400, "c": "<&>"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := decodeJudged(judged, &v); err != nil || v.A != "0.1000000000000000055511151231257827" || v.B != "1E+400" || string(v.C) != `"<&>"` {
		t.Errorf("decodeJudged() = %+v, %v; want the numbers and the text as they were written", v, err)
	}
	if err := decodeJudged(map[string]any{"z": "x"}, &v); err == nil {
		t.Error("decodeJudged() with an unknown field = nil, want a refusal")
	}
}
