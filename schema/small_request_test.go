package schema

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// smallRequest is the line of a small request that passed.
func smallRequest() gungnir.Event {
	no := false
	e := event(gungnir.EventSmallRequest).WithUsage(gungnir.Usage{InTok: 9, OutTok: 16, CostUSD: 0.001, CostEstimated: true})
	e.Adapter, e.Model, e.Effort, e.Endpoint, e.EndpointModel, e.Paid, e.Result = "opencode", "qwen3", "high", "my-server", "vendor/qwen3:free", &no, "passed"
	return e
}

// The small requests that come before the first session of a run have a line each (change model-endpoints): what was asked,
// where, what it cost and how it ended. The words of a server have no place in it.
func TestTheLedgerTakesASmallRequest(t *testing.T) {
	if !slices.Contains(gungnir.Events(), gungnir.EventSmallRequest) || gungnir.EventSmallRequest != "small_request" {
		t.Errorf("the event %q is not in Events() as small_request", gungnir.EventSmallRequest)
	}
	line, err := json.Marshal(smallRequest())
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateEvent(line); err != nil {
		t.Errorf("ValidateEvent() = %v", err)
	}
	if want := `"ygg.effort":"high"`; !strings.Contains(string(line), want) {
		t.Errorf("the line lacks %s: %s", want, line)
	}
	for _, result := range []string{"passed", "signed_reasoning", "refused", "no_answer", "not_whole", "error", "given_up", "200", "402", "503"} {
		e := smallRequest()
		e.Result = result
		if err := validateEvent(t, e); err != nil {
			t.Errorf("the result %q: %v", result, err)
		}
	}
	for name, change := range map[string]func(*gungnir.Event){
		"no result":                func(e *gungnir.Event) { e.Result = "" },
		"the words of a server":    func(e *gungnir.Event) { e.Result = "model not found" },
		"a word of a server":       func(e *gungnir.Event) { e.Result = "overloaded" },
		"a number that is no code": func(e *gungnir.Event) { e.Result = "4020" },
		"no program":               func(e *gungnir.Event) { e.Adapter = "" },
		"an effort that is none":   func(e *gungnir.Event) { e.Effort = "none" },
		"an effort of a server":    func(e *gungnir.Event) { e.Effort = "xhigh" },
		"turns":                    func(e *gungnir.Event) { e.Turns = 1 },
		"a node":                   func(e *gungnir.Event) { e.Node = "plan" },
		"a role":                   func(e *gungnir.Event) { e.Role = "planner" },
		"no model":                 func(e *gungnir.Event) { e.Model = "" },
		"no place":                 func(e *gungnir.Event) { e.Endpoint, e.EndpointModel, e.Paid = "", "", nil },
		"an address as the model":  func(e *gungnir.Event) { e.EndpointModel = "10.0.0.5:8080" },
	} {
		e := smallRequest()
		change(&e)
		if validateEvent(t, e) == nil {
			t.Errorf("a line with %s passed", name)
		}
	}
	for _, effort := range []string{"", "low", "medium", "high", "off"} {
		e := smallRequest()
		e.Effort = effort
		if err := validateEvent(t, e); err != nil {
			t.Errorf("the effort %q: %v", effort, err)
		}
	}
	// Any other field that takes a text is closed, so that no word of a server gets there, also in a field that is new.
	v := reflect.ValueOf(gungnir.Event{})
	mine := []string{"Schema", "Run", "Name", "Role", "Node", "Prev", "Adapter", "Model", "Effort", "Endpoint", "EndpointModel", "Result"}
	for i := range v.NumField() {
		f := v.Type().Field(i)
		if f.Type.Kind() != reflect.String || slices.Contains(mine, f.Name) {
			continue
		}
		e := smallRequest()
		reflect.ValueOf(&e).Elem().Field(i).SetString("model not found")
		if err := validateEvent(t, e); err == nil || !strings.Contains(err.Error(), "additional properties") {
			t.Errorf("a line with %s: %v, want it refused as a field that it has not", f.Name, err)
		}
	}
	// The effort stands on this line alone: that of a session is in run.json's steps.
	e := placed("qwen3", "my-server", "qwen3", smallRequest().Paid)
	e.Effort = "high"
	if validateEvent(t, e) == nil {
		t.Error("the line of a session with an effort passed")
	}
}

// The record keeps what the small requests cost apart from the roles, and a record from before has no such part.
func TestTheRecordTakesTheSmallRequests(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(readFixture(t, "run-record-ok-metrics.json"), &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["small_requests"]; ok {
		t.Fatal("the fixture has the part already")
	}
	doc["small_requests"] = doc["usage"]
	data, _ := json.Marshal(doc)
	if err := Validate(ContractRecord, data); err != nil {
		t.Errorf("Validate() = %v", err)
	}
	doc["small_requests"] = "0.01"
	data, _ = json.Marshal(doc)
	if Validate(ContractRecord, data) == nil {
		t.Error("a text passed as what the small requests used")
	}
}
