package schema

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

var trackerRequests = map[string]string{
	"describe": `{"version":VER,"op":"describe"}`,
	"get":      `{"version":VER,"op":"get","key":"B-525"}`,
	"list":     `{"version":VER,"op":"list","states":["open","ygg:ready"]}`,
	"add":      `{"version":VER,"op":"add","id":"a1","title":"T","body":"","state":"open"}`,
	"update":   `{"version":VER,"op":"update","key":"K-1","state":"done","expected":"open"}`,
	"delete":   `{"version":VER,"op":"delete","key":"K-1"}`,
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
		versions := []string{"3", `"1"`, "1.5"}
		if op == "describe" {
			versions = append(versions, "2")
		}
		for _, v := range versions {
			if err := ValidateTrackerRequest([]byte(strings.Replace(doc, "VER", v, 1))); !isValidation(err) {
				t.Errorf("%s version %s: %v", op, v, err)
			}
		}
	}
}

func TestValidateTrackerRequestRefusesBadRequests(t *testing.T) {
	bad := map[string]string{
		"unknown op":             `{"version":1,"op":"remove","key":"K-1"}`,
		"delete without key":     `{"version":1,"op":"delete"}`,
		"add without id":         `{"version":1,"op":"add","title":"T","body":"","state":"open"}`,
		"add title with newline": `{"version":1,"op":"add","id":"a1","title":"Add\nlogin","body":"","state":"open"}`,
		"empty key":              `{"version":1,"op":"get","key":""}`,
		"no states":              `{"version":1,"op":"list","states":[]}`,
		"state twice":            `{"version":1,"op":"list","states":["open","open"]}`,
		"report":                 `{"version":1,"op":"report","id":"r1","key":"K-1","comment":"hi"}`,
		"create":                 `{"version":1,"op":"create","id":"c1","title":"T","body":"","state":"open"}`,
		"not json":               `{`,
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
		{Version: 1, Op: gungnir.TrackerOpAdd, ID: "a1", Title: "T", Body: &body, State: "open", Labels: []string{"x"}, DependsOn: []string{"K-1"}, Type: "bug", Parent: "K-2"},
		{Version: 1, Op: gungnir.TrackerOpAdd, ID: "a1", Title: "T", Body: &empty, State: "open", Labels: []string{"x"}},
		{Version: 1, Op: gungnir.TrackerOpUpdate, Key: "K-1", State: "done", Expected: "open"},
		{Version: 1, Op: gungnir.TrackerOpUpdate, Key: "K-1", ID: "c1", Comment: "hi"},
		{Version: 1, Op: gungnir.TrackerOpDelete, Key: "K-1"},
	}
	for _, target := range []*gungnir.TrackerTarget{nil, {Scope: "acme/shop", URL: "https://api.github.com"}} {
		for _, r := range reqs {
			r.Target = target
			for _, ms := range [][]string{nil, {"open", "ygg:ready"}} {
				r.MappedStates = ms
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
	"describe": `{"version":VER,"op":"describe","versions":[1],"tracker":"github","fields":[],"can":{"comment":true,"edit":true,"state":true,"add":true,"delete":false},"public":"yes"}`,
	"get":      `{"version":VER,"op":"get","item":` + wireItem + `}`,
	"list":     `{"version":VER,"op":"list","items":[` + wireItem + `]}`,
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
		versions := []string{"3", `"1"`, "1.5"}
		if op == "describe" {
			versions = append(versions, "2")
		}
		for _, v := range versions {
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
		"report":               `{"version":1,"op":"report"}`,
		"create with an item":  `{"version":1,"op":"create","item":` + wireItem + `}`,
		"get without item":     `{"version":1,"op":"get"}`,
		"describe extra field": `{"version":1,"op":"describe","versions":[1],"tracker":"g","fields":[],"can":{"comment":true,"edit":true,"state":true,"add":true,"delete":true},"public":"no","x":1}`,
		"describe bad field":   `{"version":1,"op":"describe","versions":[1],"tracker":"g","fields":["stage"],"can":{"comment":true,"edit":true,"state":true,"add":true,"delete":true},"public":"no"}`,
		"describe versions 0":  `{"version":1,"op":"describe","versions":[0],"tracker":"g","fields":[],"can":{"comment":true,"edit":true,"state":true,"add":true,"delete":true},"public":"no"}`,
		"describe can partial": `{"version":1,"op":"describe","versions":[1],"tracker":"g","fields":[],"can":{"comment":true,"edit":true,"state":true,"add":true},"public":"no"}`,
		"not json":             `{`,
	}
	for name, doc := range bad {
		if err := ValidateTrackerAnswer([]byte(doc)); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateTrackerAnswerRefusesACanWithoutEachAbility(t *testing.T) {
	const head = `{"version":1,"op":"describe","versions":[1],"tracker":"g","fields":[],"can":`
	const tail = `,"public":"no"}`
	abilities := []string{"comment", "edit", "state", "add", "delete"}
	can := func(skip, extra string) string {
		var parts []string
		for _, a := range abilities {
			if a != skip {
				parts = append(parts, `"`+a+`":true`)
			}
		}
		if extra != "" {
			parts = append(parts, `"`+extra+`":true`)
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	if err := ValidateTrackerAnswer([]byte(head + can("", "") + tail)); err != nil {
		t.Fatalf("all five: %v", err)
	}
	for _, a := range abilities {
		if err := ValidateTrackerAnswer([]byte(head + can(a, "") + tail)); !isValidation(err) {
			t.Errorf("can without %s: %v", a, err)
		}
	}
	for _, extra := range []string{"move", "create"} {
		if err := ValidateTrackerAnswer([]byte(head + can("", extra) + tail)); !isValidation(err) {
			t.Errorf("can holding %s: %v", extra, err)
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
	empty := `{"version":1,"op":"update","error":{"kind":"invalid","message":""}}`
	if err := ValidateTrackerAnswer([]byte(empty)); !isValidation(err) {
		t.Errorf("empty message: %v", err)
	}
	extra := `{"version":1,"op":"update","error":{"kind":"invalid","message":"m","x":1}}`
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
			Can: &gungnir.TrackerCan{Comment: true, Edit: true, State: true, Add: true, Delete: true}, Public: "unknown"},
		{Version: 1, Op: gungnir.TrackerOpGet, Item: &item},
		{Version: 1, Op: gungnir.TrackerOpList, Items: []gungnir.TrackerWireItem{item}},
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

func TestValidateTrackerAnswerAcceptsBlockedBy(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"op":"get","item":{"ref":"r","key":"K-1","title":"T","body":"","state":"open","blocked_by":["K-2"]}}`,
		`{"version":1,"op":"describe","versions":[1],"tracker":"beads","fields":["blocked_by","type"],"can":{"comment":true,"edit":true,"state":true,"add":true,"delete":true},"public":"unknown"}`,
	} {
		if err := ValidateTrackerAnswer([]byte(doc)); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
	// The Go type writes blocked_by; that output must validate too.
	item := gungnir.TrackerWireItem{Ref: "r", Key: "K-1", Title: "T", Body: "", State: "open", BlockedBy: []string{"K-2"}}
	data, err := json.Marshal(gungnir.TrackerAnswer{Version: 1, Op: gungnir.TrackerOpGet, Item: &item})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateTrackerAnswer(data); err != nil {
		t.Errorf("%s: %v", data, err)
	}
	if err := ValidateTrackerAnswer([]byte(`{"version":1,"op":"get","item":{"ref":"r","key":"K-1","title":"T","body":"","state":"open","blocked_by":[""]}}`)); !isValidation(err) {
		t.Errorf("empty blocked_by: %v", err)
	}
}

func TestValidateTrackerAnswerAcceptsLeftOut(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"op":"list","items":[],"left_out":2}`,
		`{"version":1,"op":"list","items":[],"left_out":0}`,
		`{"version":1,"op":"list","items":[]}`,
	} {
		if err := ValidateTrackerAnswer([]byte(doc)); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
}

func TestValidateTrackerAnswerRefusesBadLeftOut(t *testing.T) {
	for _, v := range []string{"-1", "1.5", `"2"`} {
		doc := `{"version":1,"op":"list","items":[],"left_out":` + v + `}`
		if err := ValidateTrackerAnswer([]byte(doc)); !isValidation(err) {
			t.Errorf("left_out %s: %v", v, err)
		}
	}
}

func TestValidateTrackerAnswerRefusesLeftOutOutsideList(t *testing.T) {
	ver := func(op string) string { return strings.Replace(trackerAnswers[op], "VER", "1", 1) }
	with := func(doc, v string) string { return strings.TrimSuffix(doc, "}") + `,"left_out":` + v + `}` }
	for name, c := range map[string][2]string{
		"describe": {ver("describe"), "1"},
		"get":      {ver("get"), "0"},
		"add":      {ver("add"), "1"},
		"update":   {`{"version":1,"op":"update"}`, "1"},
		"delete":   {`{"version":1,"op":"delete"}`, "1"},
		"failed":   {`{"version":1,"op":"list","error":{"kind":"unreachable","message":"down"}}`, "1"},
	} {
		if err := ValidateTrackerAnswer([]byte(c[0])); err != nil {
			t.Errorf("%s without left_out: %v", name, err)
		}
		if err := ValidateTrackerAnswer([]byte(with(c[0], c[1]))); !isValidation(err) {
			t.Errorf("%s with left_out: %v", name, err)
		}
	}
}

func TestValidateTrackerAnswerAcceptsWhatTheGoTypeWritesForLeftOut(t *testing.T) {
	b, err := json.Marshal(gungnir.TrackerAnswer{Version: 1, Op: gungnir.TrackerOpList, Items: []gungnir.TrackerWireItem{}, LeftOut: 3})
	want := `{"version":1,"op":"list","items":[],"left_out":3}`
	if err != nil || string(b) != want {
		t.Fatalf("got %s, %v; want %s", b, err, want)
	}
	if err := ValidateTrackerAnswer(b); err != nil {
		t.Errorf("%s: %v", b, err)
	}
}

func TestValidateTrackerRequestAcceptsMappedStates(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"op":"describe","mapped_states":["open","closed:completed"]}`,
		`{"version":1,"op":"get","key":"K-1","mapped_states":["open"]}`,
		`{"version":1,"op":"list","states":["open"],"mapped_states":["open","ygg:ready"]}`,
		`{"version":1,"op":"add","id":"a1","title":"T","body":"","state":"open","mapped_states":["open"]}`,
		`{"version":1,"op":"update","key":"K-1","state":"ygg:ready","mapped_states":["open","ygg:ready"]}`,
		`{"version":1,"op":"delete","key":"K-1","mapped_states":["open"]}`,
	} {
		if err := ValidateTrackerRequest([]byte(doc)); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
}

func TestValidateTrackerRequestRefusesBadMappedStates(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"op":"describe","mapped_states":[]}`,
		`{"version":1,"op":"get","key":"K-1","mapped_states":["open","open"]}`,
		`{"version":1,"op":"get","key":"K-1","mapped_states":[""]}`,
		`{"version":1,"op":"get","key":"K-1","mapped_states":"open"}`,
	} {
		if err := ValidateTrackerRequest([]byte(doc)); !isValidation(err) {
			t.Errorf("%s: %v", doc, err)
		}
	}
}

func TestValidateTrackerRequestAcceptsUnnamedFields(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"op":"get","key":"K-1","future":{"x":1}}`,
		`{"version":1,"op":"describe","key":"B-1"}`,
		`{"version":1,"op":"add","id":"a1","title":"T","body":"","state":"open","stage":"ready"}`,
		`{"version":1,"op":"delete","key":"K-1","state":"done"}`,
		`{"version":1,"op":"update","key":"K-1","state":"done","move":{"to":"done","expected":"open"}}`,
	} {
		if err := ValidateTrackerRequest([]byte(doc)); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
}

func TestValidateTrackerAnswerRefusesUnnamedFields(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"op":"delete","mapped_states":["open"]}`,
		`{"version":1,"op":"update","future":1}`,
	} {
		if err := ValidateTrackerAnswer([]byte(doc)); !isValidation(err) {
			t.Errorf("%s: %v", doc, err)
		}
	}
}

func TestTrackerProtocolRootAcceptsEachDocument(t *testing.T) {
	root, err := compile("tracker-protocol.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, docs := range []map[string]string{trackerRequests, trackerAnswers} {
		for op, doc := range docs {
			v, err := jsonschema.UnmarshalJSON(strings.NewReader(strings.Replace(doc, "VER", "1", 1)))
			if err != nil {
				t.Fatal(err)
			}
			if err := root.Validate(v); err != nil {
				t.Errorf("%s: %v", op, err)
			}
		}
	}
}

func TestValidateTrackerRequestVersions(t *testing.T) {
	const settings = `,"target":{"scope":"/srv/tracker","settings":{"run":"container","sync":" yes é "}}}`
	for op, doc := range trackerRequests {
		v1 := strings.Replace(doc, "VER", "1", 1)
		v2 := strings.Replace(doc, "VER", "2", 1)
		with := func(d, tail string) []byte { return []byte(strings.TrimSuffix(d, "}") + tail) }
		if err := ValidateTrackerRequest(with(v1, settings)); !isValidation(err) {
			t.Errorf("%s: version 1 with settings: %v", op, err)
		}
		if op == "describe" {
			for _, d := range [][]byte{[]byte(v2), with(v2, settings)} {
				if err := ValidateTrackerRequest(d); !isValidation(err) {
					t.Errorf("%s: %v", d, err)
				}
			}
			continue
		}
		for _, d := range [][]byte{[]byte(v2), with(v2, settings), with(v2, `,"target":{"scope":"s"}}`)} {
			if err := ValidateTrackerRequest(d); err != nil {
				t.Errorf("%s: %v", d, err)
			}
		}
		for _, bad := range []string{`{}`, `null`, `[]`, `{"run":true}`, `{"run":1}`, `{"run":""}`, `{"run":{}}`, `{"run":" "}`, `{"run":"\u00a0\u3000"}`, `{"run":"a\u0000"}`, `{"run":"a\tb"}`, `{"run":"a\n"}`, `{"run":"a\u007f"}`, `{"run":"a\u009f"}`, `{"run":"a\u2028"}`, `{"Run":"host"}`, `{"pull-after":"5m"}`, `{"":"x"}`} {
			if err := ValidateTrackerRequest(with(v2, `,"target":{"settings":`+bad+`}}`)); !isValidation(err) {
				t.Errorf("%s: settings %s: %v", op, bad, err)
			}
		}
	}
	// What the Go types write validates, and a target without settings is written as before.
	body := ""
	req := gungnir.TrackerRequest{Version: gungnir.TrackerProtocolVersionSettings, Op: gungnir.TrackerOpAdd, ID: "a1", Title: "T", Body: &body, State: "open",
		Target: &gungnir.TrackerTarget{Scope: "s", Settings: map[string]string{gungnir.TrackerSettingRun: gungnir.TrackerRunContainer}}}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"settings":{"run":"container"}`) {
		t.Errorf("settings are not written: %s", data)
	}
	if err := ValidateTrackerRequest(data); err != nil {
		t.Errorf("%s: %v", data, err)
	}
	for _, s := range []map[string]string{nil, {}} {
		got, err := json.Marshal(gungnir.TrackerTarget{Scope: "s", Settings: s})
		if err != nil || string(got) != `{"scope":"s"}` {
			t.Errorf("a target without settings: %s, %v", got, err)
		}
	}
}

func TestValidateTrackerAnswerChecksTheNewsOfTheCopy(t *testing.T) {
	failed := func(op string) string {
		return `{"version":VER,"op":"` + op + `","error":{"kind":"unreachable","message":"down"}}`
	}
	answers := map[string]string{}
	for op, doc := range trackerAnswers {
		answers[op] = doc
		if op != "describe" {
			answers[op+" failed"] = failed(op)
		}
	}
	answers["describe failed"] = failed("describe")
	check := func(doc, ver, field string) error {
		return ValidateTrackerAnswer([]byte(strings.TrimSuffix(strings.Replace(doc, "VER", ver, 1), "}") + "," + field + "}"))
	}
	for name, doc := range answers {
		describe := strings.HasPrefix(name, "describe")
		read := name == "get" || name == "list"
		if !describe {
			if err := ValidateTrackerAnswer([]byte(strings.Replace(doc, "VER", "2", 1))); err != nil {
				t.Errorf("%s of version 2: %v", name, err)
			}
		} else if err := ValidateTrackerAnswer([]byte(strings.Replace(doc, "VER", "2", 1))); !isValidation(err) {
			t.Errorf("%s of version 2: %v", name, err)
		}
		for field, may := range map[string]bool{
			`"not_sent":"the push failed"`:      !describe,
			`"stale":"the agent is off"`:        read,
			`"as_of":"2026-12-25T10:00:00Z"`:    read,
			`"as_of":"2026-12-25T10:00:00.25Z"`: read,
		} {
			err := check(doc, "2", field)
			if may && err != nil {
				t.Errorf("%s: %s: %v", name, field, err)
			}
			if !may && !isValidation(err) {
				t.Errorf("%s: %s is taken: %v", name, field, err)
			}
			if err := check(doc, "1", field); !isValidation(err) {
				t.Errorf("%s of version 1: %s: %v", name, field, err)
			}
		}
		for _, field := range []string{
			`"not_sent":""`, `"not_sent":1`, `"not_sent":" "`, `"stale":"  "`, `"stale":"\u00a0\u2003"`,
			`"not_sent":"a\u0000"`, `"not_sent":"a\tb"`, `"not_sent":"a\u001bb"`, `"stale":"a\u007f"`, `"stale":"a\u0080"`, `"stale":"a\u009fb"`, `"not_sent":"a\u0085"`, `"not_sent":"a\nb"`, `"stale":""`, `"stale":"a\rb"`, `"stale":"a\u2028b"`,
			`"as_of":""`, `"as_of":"yesterday"`, `"as_of":"2026-12-25"`, `"as_of":"2026-12-25 10:00:00Z"`,
			`"as_of":"2026-02-30T10:00:00Z"`, `"as_of":"2026-12-31T23:59:60Z"`, `"as_of":"2026-12-25T10:00:00+01:00"`, `"as_of":"2026-13-25T10:00:00Z"`, `"as_of":"2026-12-25T24:00:00Z"`, `"as_of":1`,
		} {
			if err := check(doc, "2", field); !isValidation(err) {
				t.Errorf("%s: %s is taken: %v", name, field, err)
			}
		}
	}
	for _, a := range []gungnir.TrackerAnswer{
		{Version: 2, Op: gungnir.TrackerOpList, Items: []gungnir.TrackerWireItem{}, Stale: "s", AsOf: "2026-12-25T10:00:00Z", NotSent: "n"},
		{Version: 2, Op: gungnir.TrackerOpUpdate, NotSent: "n"},
	} {
		data, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateTrackerAnswer(data); err != nil {
			t.Errorf("%s: %v", data, err)
		}
	}
}
