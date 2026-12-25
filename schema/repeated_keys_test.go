package schema

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
		wantRepeated(t, filepath.Base(name), Validate(c, []byte(doc)), "(document)", key)
	}
}

// wantRepeated checks that err is a *ValidationError that gives the place of the object and the repeated key.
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
		"at the top":   {`{"decisions": [{"id": "x", "text": "y"}], "decisions": [{"id": "a", "text": "b"}]}`, "(document)", "decisions"},
		"in a list":    {`{"decisions": [{"id": "a", "text": "c", "text": "b"}]}`, "/decisions/0", "text"},
		"with escapes": {`{"decisions": [{"id": "a", "te\u0078t": "c", "text": "b"}]}`, "/decisions/0", "text"},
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
	wantRepeated(t, "a tracker request", ValidateTrackerRequest([]byte(`{"op": "a", "op": "b"}`)), "(document)", "op")
	wantRepeated(t, "a tracker answer", ValidateTrackerAnswer([]byte(`{"op": "a", "op": "b"}`)), "(document)", "op")
}

// The check of repeated keys builds no text for a member that is fine, so its memory, and with it its time, grows with
// the size of the document and not with the length of the keys above each value.
func TestTheRepeatedKeyCheckIsLinear(t *testing.T) {
	zeros := func(n int) string { return "[" + strings.TrimSuffix(strings.Repeat("0,", n), ",") + "]" }
	for name, doc := range map[string]string{
		"a long key over a long list":     `{"` + strings.Repeat("k", 100_000) + `":` + zeros(20_000) + `}`,
		"a long list under 9,000 objects": strings.Repeat(`{"k":`, 9_000) + zeros(50_000) + strings.Repeat("}", 9_000),
	} {
		dec := json.NewDecoder(strings.NewReader(doc))
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err := refuseRepeatedKeys(dec)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got, most := after.TotalAlloc-before.TotalAlloc, uint64(100*len(doc)); got > most {
			t.Errorf("%s: a document of %d bytes took %d bytes of memory, want at most %d", name, len(doc), got, most)
		}
	}
}

// A key comes from outside, so a message prints it once, cut, and quoted unless it is a plain name.
func TestARepeatedKeyIsPrintedShortAndQuoted(t *testing.T) {
	long := strings.Repeat("k", 100_000)
	for name, c := range map[string]struct{ doc, want string }{
		"plain":            {`{"a.b_c-1": 0, "a.b_c-1": 1}`, `(document): key a.b_c-1 appears twice in one object`},
		"empty":            {`{"": 0, "": 1}`, `(document): key "" appears twice in one object`},
		"a line break":     {`{"a\nb": 0, "a\nb": 1}`, `(document): key "a\nb" appears twice in one object`},
		"long":             {`{"` + long + `": 0, "` + long + `": 1}`, `(document): key "` + long[:64] + `"… appears twice in one object`},
		"under a list":     {`{"a": [0, {"b/c~": {"x": 0, "x": 1}}]}`, `/a/1/b~1c~0: key x appears twice in one object`},
		"under odd keys":   {`{"a\u001b[2J": {"x": 0, "x": 1}}`, `"/a\x1b[2J": key x appears twice in one object`},
		"under a long key": {`{"` + long + `": {"x": 0, "x": 1}}`, `"/` + long[:199] + `"…: key x appears twice in one object`},
	} {
		_, err := readJSON([]byte(c.doc))
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: readJSON() = %.400v; want %s", name, err, c.want)
		}
	}
	deep := strings.Repeat(`{"k":`, 9_000) + `{"x": 0, "x": 1}` + strings.Repeat("}", 9_000)
	if _, err := readJSON([]byte(deep)); err == nil || len(err.Error()) > 300 {
		t.Errorf("9,000 deep: readJSON() = %.400v; want a short refusal", err)
	}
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
