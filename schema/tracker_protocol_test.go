package schema

import (
	"encoding/json"
	"errors"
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
		"unknown op":              `{"version":1,"op":"delete"}`,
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

func TestValidateTrackerRequestAcceptsWhatTheGoTypeWrites(t *testing.T) {
	body, empty := "text", ""
	reqs := []gungnir.TrackerRequest{
		{Version: 1, Op: gungnir.TrackerOpDescribe},
		{Version: 1, Op: gungnir.TrackerOpGet, Key: "K-1"},
		{Version: 1, Op: gungnir.TrackerOpList, States: []string{"open"}},
		{Version: 1, Op: gungnir.TrackerOpReport, Key: "K-1", ID: "r1", Comment: "hi", Move: &gungnir.TrackerMove{To: "a", Expected: "b"}},
		{Version: 1, Op: gungnir.TrackerOpCreate, ID: "c1", Title: "T", Body: &body, State: "open", Labels: []string{"x"}, DependsOn: []string{"K-1"}, Type: "bug", Parent: "K-2"},
		{Version: 1, Op: gungnir.TrackerOpCreate, ID: "c1", Title: "T", Body: &empty, State: "open"},
	}
	for _, r := range reqs {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateTrackerRequest(data); err != nil {
			t.Errorf("%s: %v", data, err)
		}
	}
}
