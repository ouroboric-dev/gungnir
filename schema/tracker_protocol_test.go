package schema

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

var trackerRequests = map[string]string{
	"describe": `{"version":VER,"op":"describe"}`,
	"get":      `{"version":VER,"op":"get","key":"B-525"}`,
	"list":     `{"version":VER,"op":"list","states":["open","ygg:ready"]}`,
	"report":   `{"version":VER,"op":"report","id":"r1","key":"B-525","comment":"done","move":{"to":"done","expected":"open"}}`,
	"create": `{"version":VER,"op":"create","id":"c1","title":"Add login","body":"","state":"open",` +
		`"labels":["a"],"depends_on":["B-1"],"type":"task","parent":"B-2"}`,
	"add":    `{"version":VER,"op":"add","id":"a1","title":"T","body":"","state":"open"}`,
	"update": `{"version":VER,"op":"update","key":"K-1","state":"done","expected":"open"}`,
	"delete": `{"version":VER,"op":"delete","key":"K-1"}`,
}

func isValidation(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve) && ve.Contract == ContractTrackerProtocol
}

func TestValidateTrackerRequestAcceptsEachOperation(t *testing.T) {
	for op, doc := range trackerRequests {
		if err := ValidateTrackerRequest([]byte(strings.Replace(doc, "VER", "1", 1))); err != nil {
			t.Errorf("%s: %v", op, err)
		}
	}
}

func TestValidateTrackerRequestRefusesAMissingVersion(t *testing.T) {
	for op, doc := range trackerRequests {
		missing := strings.Replace(doc, `"version":VER,`, "", 1)
		if err := ValidateTrackerRequest([]byte(missing)); !isValidation(err) {
			t.Errorf("%s without version: %v", op, err)
		}
		for _, v := range []string{"2", `"1"`, "1.5"} {
			if err := ValidateTrackerRequest([]byte(strings.Replace(doc, "VER", v, 1))); !isValidation(err) {
				t.Errorf("%s version %s: %v", op, v, err)
			}
		}
	}
}

func TestValidateTrackerRequestRefusesBadRequests(t *testing.T) {
	bad := map[string]string{
		"extra field on describe": `{"version":1,"op":"describe","key":"B-1"}`,
		"unknown op":              `{"version":1,"op":"remove","key":"K-1"}`,
		"delete without key":      `{"version":1,"op":"delete"}`,
		"delete with state":       `{"version":1,"op":"delete","key":"K-1","state":"done"}`,
		"add without id":          `{"version":1,"op":"add","title":"T","body":"","state":"open"}`,
		"empty key":               `{"version":1,"op":"get","key":""}`,
		"no states":               `{"version":1,"op":"list","states":[]}`,
		"state twice":             `{"version":1,"op":"list","states":["open","open"]}`,
		"move only to":            `{"version":1,"op":"report","id":"r","key":"K","comment":"c","move":{"to":"done"}}`,
		"move only expected":      `{"version":1,"op":"report","id":"r","key":"K","comment":"c","move":{"expected":"open"}}`,
		"title with newline":      `{"version":1,"op":"create","id":"c","title":"Add\nlogin","body":"","state":"open"}`,
		"create with stage":       `{"version":1,"op":"create","id":"c","title":"T","body":"","state":"open","stage":"ready"}`,
		"not json":                `{`,
	}
	for name, doc := range bad {
		if err := ValidateTrackerRequest([]byte(doc)); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateTrackerRequestChecksUpdate(t *testing.T) {
	good := []string{
		`{"version":1,"op":"update","key":"K-1","state":"done","expected":"open"}`,
		`{"version":1,"op":"update","key":"K-1","id":"c1","comment":"hi"}`,
		`{"version":1,"op":"update","key":"K-1","title":"T","body":""}`,
	}
	for _, doc := range good {
		if err := ValidateTrackerRequest([]byte(doc)); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
	bad := map[string]string{
		"nothing to change":      `{"version":1,"op":"update","key":"K-1"}`,
		"expected without state": `{"version":1,"op":"update","key":"K-1","expected":"open"}`,
		"comment without id":     `{"version":1,"op":"update","key":"K-1","comment":"hi"}`,
		"move":                   `{"version":1,"op":"update","key":"K-1","state":"done","move":{"to":"done","expected":"open"}}`,
		"id without comment":     `{"version":1,"op":"update","key":"K-1","id":"c1","state":"done"}`,
	}
	for name, doc := range bad {
		if err := ValidateTrackerRequest([]byte(doc)); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateTrackerRequestAcceptsWhatTheGoTypeWrites(t *testing.T) {
	body, empty := "text", ""
	reqs := []gungnir.TrackerRequest{
		{Version: 1, Op: gungnir.TrackerOpDescribe},
		{Version: 1, Op: gungnir.TrackerOpGet, Key: "K-1"},
		{Version: 1, Op: gungnir.TrackerOpList, States: []string{"open"}},
		{Version: 1, Op: gungnir.TrackerOpReport, Key: "K-1", ID: "r1", Comment: "hi", Move: &gungnir.TrackerMove{To: "a", Expected: "b"}},
		{Version: 1, Op: gungnir.TrackerOpCreate, ID: "c1", Title: "T", Body: &body, State: "open", Labels: []string{"x"}, DependsOn: []string{"K-1"}, Type: "bug", Parent: "K-2"},
		{Version: 1, Op: gungnir.TrackerOpCreate, ID: "c1", Title: "T", Body: &empty, State: "open"},
		{Version: 1, Op: gungnir.TrackerOpAdd, ID: "a1", Title: "T", Body: &empty, State: "open", Labels: []string{"x"}},
		{Version: 1, Op: gungnir.TrackerOpUpdate, Key: "K-1", State: "done", Expected: "open"},
		{Version: 1, Op: gungnir.TrackerOpUpdate, Key: "K-1", ID: "c1", Comment: "hi"},
		{Version: 1, Op: gungnir.TrackerOpDelete, Key: "K-1"},
	}
	for _, target := range []*gungnir.TrackerTarget{nil, {Scope: "acme/shop", URL: "https://api.github.com"}} {
		for _, r := range reqs {
			r.Target = target
			data, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateTrackerRequest(data); err != nil {
				t.Errorf("%s: %v", data, err)
			}
		}
	}
}

func TestValidateTrackerRequestAcceptsATarget(t *testing.T) {
	targets := []string{
		`{"scope":"acme/shop","url":"https://api.github.com"}`,
		`{"scope":"acme/shop"}`,
		`{"url":"https://api.github.com"}`,
		`{}`,
	}
	for op, doc := range trackerRequests {
		base := strings.Replace(doc, "VER", "1", 1)
		for _, target := range targets {
			withTarget := strings.TrimSuffix(base, "}") + `,"target":` + target + "}"
			if err := ValidateTrackerRequest([]byte(withTarget)); err != nil {
				t.Errorf("%s: %s: %v", op, withTarget, err)
			}
		}
	}
	notURL := `{"version":1,"op":"describe","target":{"url":"not a url"}}`
	if err := ValidateTrackerRequest([]byte(notURL)); err != nil {
		t.Errorf("not a url: %v", err)
	}
}

func TestValidateTrackerRequestRefusesABadTarget(t *testing.T) {
	for _, x := range []string{`"acme/shop"`, `[]`, `null`, `{"scope":"acme/shop","token":"x"}`, `{"token_env":"X"}`,
		`{"scope":1}`, `{"url":true}`, `{"scope":""}`, `{"url":""}`} {
		doc := `{"version":1,"op":"get","key":"B-1","target":` + x + `}`
		if err := ValidateTrackerRequest([]byte(doc)); !isValidation(err) {
			t.Errorf("target %s: %v", x, err)
		}
	}
}

const wireItem = `{"ref":"r","key":"B-1","title":"T","body":"","state":"open"}`

var trackerAnswers = map[string]string{
	"describe": `{"version":VER,"op":"describe","versions":[1],"tracker":"github","fields":[],"can":{"comment":true,"move":true,"create":false},"public":"yes"}`,
	"get":      `{"version":VER,"op":"get","item":` + wireItem + `}`,
	"list":     `{"version":VER,"op":"list","items":[` + wireItem + `]}`,
	"report":   `{"version":VER,"op":"report"}`,
	"create":   `{"version":VER,"op":"create","item":` + wireItem + `}`,
	"add":      `{"version":VER,"op":"add","item":` + wireItem + `}`,
	"update":   `{"version":VER,"op":"update"}`,
	"delete":   `{"version":VER,"op":"delete"}`,
}

func TestValidateTrackerAnswerAcceptsEachOperation(t *testing.T) {
	for op, doc := range trackerAnswers {
		if err := ValidateTrackerAnswer([]byte(strings.Replace(doc, "VER", "1", 1))); err != nil {
			t.Errorf("%s: %v", op, err)
		}
	}
	empty := `{"version":1,"op":"list","items":[]}`
	if err := ValidateTrackerAnswer([]byte(empty)); err != nil {
		t.Errorf("empty list: %v", err)
	}
}

func TestValidateTrackerAnswerChecksPublic(t *testing.T) {
	doc := trackerAnswers["describe"]
	for _, p := range []string{`"yes"`, `"no"`, `"unknown"`} {
		d := strings.Replace(strings.Replace(doc, "VER", "1", 1), `"yes"`, p, 1)
		if err := ValidateTrackerAnswer([]byte(d)); err != nil {
			t.Errorf("public %s: %v", p, err)
		}
	}
	base := strings.Replace(doc, "VER", "1", 1)
	for _, p := range []string{"true", `"true"`, `"maybe"`} {
		if err := ValidateTrackerAnswer([]byte(strings.Replace(base, `"yes"`, p, 1))); !isValidation(err) {
			t.Errorf("public %s: %v", p, err)
		}
	}
	missing := strings.Replace(base, `,"public":"yes"`, "", 1)
	if err := ValidateTrackerAnswer([]byte(missing)); !isValidation(err) {
		t.Errorf("missing public: %v", err)
	}
}

func TestValidateTrackerAnswerRefusesABadVersion(t *testing.T) {
	for op, doc := range trackerAnswers {
		missing := strings.Replace(doc, `"version":VER,`, "", 1)
		if err := ValidateTrackerAnswer([]byte(missing)); !isValidation(err) {
			t.Errorf("%s without version: %v", op, err)
		}
		for _, v := range []string{"2", `"1"`, "1.5"} {
			if err := ValidateTrackerAnswer([]byte(strings.Replace(doc, "VER", v, 1))); !isValidation(err) {
				t.Errorf("%s version %s: %v", op, v, err)
			}
		}
	}
}

func TestValidateTrackerAnswerRefusesBadAnswers(t *testing.T) {
	bad := map[string]string{
		"stage on item":        `{"version":1,"op":"get","item":{"ref":"r","key":"B-1","title":"T","body":"","state":"open","stage":"ready"}}`,
		"error with items":     `{"version":1,"op":"list","items":[],"error":{"kind":"invalid","message":"m"}}`,
		"report with a field":  `{"version":1,"op":"report","item":` + wireItem + `}`,
		"report with items":    `{"version":1,"op":"report","items":[]}`,
		"get without item":     `{"version":1,"op":"get"}`,
		"describe extra field": `{"version":1,"op":"describe","versions":[1],"tracker":"g","fields":[],"can":{"comment":true,"move":true,"create":true},"public":"no","x":1}`,
		"describe bad field":   `{"version":1,"op":"describe","versions":[1],"tracker":"g","fields":["stage"],"can":{"comment":true,"move":true,"create":true},"public":"no"}`,
		"describe versions 0":  `{"version":1,"op":"describe","versions":[0],"tracker":"g","fields":[],"can":{"comment":true,"move":true,"create":true},"public":"no"}`,
		"describe can partial": `{"version":1,"op":"describe","versions":[1],"tracker":"g","fields":[],"can":{"comment":true,"move":true},"public":"no"}`,
		"not json":             `{`,
	}
	for name, doc := range bad {
		if err := ValidateTrackerAnswer([]byte(doc)); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateTrackerAnswerAcceptsOnlyTheNineErrorKinds(t *testing.T) {
	answer := func(kind, extra string) []byte {
		return []byte(`{"version":1,"op":"get","error":{"kind":"` + kind + `","message":"m"` + extra + `}}`)
	}
	var kinds []string
	for _, k := range gungnir.AllTrackerErrorKinds() {
		kinds = append(kinds, string(k))
	}
	if len(kinds) != 9 {
		t.Fatalf("kinds = %v", kinds)
	}
	raw, err := files.ReadFile("tracker-protocol.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs struct {
			Error struct {
				Properties struct {
					Kind struct {
						Enum []string `json:"enum"`
					} `json:"kind"`
				} `json:"properties"`
			} `json:"error"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Defs.Error.Properties.Kind.Enum; !slices.Equal(got, kinds) {
		t.Fatalf("schema enum = %v, want %v", got, kinds)
	}
	for _, k := range kinds {
		extra := ""
		if k == "moved" {
			extra = `,"state":"closed"`
		}
		if err := ValidateTrackerAnswer(answer(k, extra)); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	for _, k := range []string{"timeout", "moved_by_someone_else"} {
		if err := ValidateTrackerAnswer(answer(k, "")); !isValidation(err) {
			t.Errorf("%s: %v", k, err)
		}
	}
	if err := ValidateTrackerAnswer(answer("moved", "")); !isValidation(err) {
		t.Errorf("moved without state: %v", err)
	}
	empty := `{"version":1,"op":"report","error":{"kind":"invalid","message":""}}`
	if err := ValidateTrackerAnswer([]byte(empty)); !isValidation(err) {
		t.Errorf("empty message: %v", err)
	}
	extra := `{"version":1,"op":"report","error":{"kind":"invalid","message":"m","x":1}}`
	if err := ValidateTrackerAnswer([]byte(extra)); !isValidation(err) {
		t.Errorf("extra error field: %v", err)
	}
}

func TestValidateTrackerAnswerChecksTheNewErrors(t *testing.T) {
	good := []string{
		`{"version":1,"op":"update","error":{"kind":"unknown_state","message":"no such state"}}`,
		`{"version":1,"op":"update","error":{"kind":"unknown_state","message":"no such state","states":["open","done"]}}`,
		`{"version":1,"op":"update","error":{"kind":"transition_refused","message":"the workflow does not allow open to done"}}`,
		`{"version":1,"op":"delete","error":{"kind":"unsupported","message":"m"}}`,
		`{"version":1,"op":"add","error":{"kind":"invalid","message":"m"}}`,
	}
	for _, doc := range good {
		if err := ValidateTrackerAnswer([]byte(doc)); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
	bad := []string{
		`{"version":1,"op":"update","error":{"kind":"not_found","message":"m","states":["open"]}}`,
		`{"version":1,"op":"update","error":{"kind":"transition_refused","message":"m","states":["open"]}}`,
		`{"version":1,"op":"update","error":{"kind":"unknown_state","message":"m","states":[]}}`,
		`{"version":1,"op":"update","error":{"kind":"unknown_state","message":"m","states":["a","a"]}}`,
		`{"version":1,"op":"update","item":` + wireItem + `}`,
		`{"version":1,"op":"delete","item":` + wireItem + `}`,
		`{"version":1,"op":"add"}`,
	}
	for _, doc := range bad {
		if err := ValidateTrackerAnswer([]byte(doc)); !isValidation(err) {
			t.Errorf("%s: %v", doc, err)
		}
	}
}

func TestValidateTrackerAnswerAcceptsWhatTheGoTypeWrites(t *testing.T) {
	item := gungnir.TrackerWireItem{Ref: "r", Key: "K-1", Title: "T", Body: "", State: "open", Labels: []string{"x"}}
	answers := []gungnir.TrackerAnswer{
		{Version: 1, Op: gungnir.TrackerOpDescribe, Versions: []int{1}, Tracker: "github", Fields: []string{"url"},
			Can: &gungnir.TrackerCan{Comment: true}, Public: "unknown"},
		{Version: 1, Op: gungnir.TrackerOpGet, Item: &item},
		{Version: 1, Op: gungnir.TrackerOpList, Items: []gungnir.TrackerWireItem{item}},
		{Version: 1, Op: gungnir.TrackerOpReport},
		{Version: 1, Op: gungnir.TrackerOpCreate, Item: &item},
		{Version: 1, Op: gungnir.TrackerOpGet, Error: &gungnir.TrackerError{Kind: gungnir.TrackerErrorMoved, Message: "m", State: "done"}},
		{Version: 1, Op: gungnir.TrackerOpAdd, Item: &item},
		{Version: 1, Op: gungnir.TrackerOpUpdate},
		{Version: 1, Op: gungnir.TrackerOpDelete},
		{Version: 1, Op: gungnir.TrackerOpUpdate, Error: &gungnir.TrackerError{Kind: gungnir.TrackerErrorUnknownState, Message: "m", States: []string{"open"}}},
		{Version: 1, Op: gungnir.TrackerOpUpdate, Error: &gungnir.TrackerError{Kind: gungnir.TrackerErrorTransitionRefused, Message: "m"}},
	}
	for _, a := range answers {
		data, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateTrackerAnswer(data); err != nil {
			t.Errorf("%s: %v", data, err)
		}
	}
}
