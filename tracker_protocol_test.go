package gungnir

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func decodeStrict(data string, v any) error {
	dec := json.NewDecoder(strings.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func TestTrackerProtocolConstants(t *testing.T) {
	t.Parallel()
	if TrackerProtocolVersion != 1 {
		t.Fatalf("version = %d", TrackerProtocolVersion)
	}
	ops := []TrackerOp{TrackerOpDescribe, TrackerOpGet, TrackerOpList, TrackerOpReport, TrackerOpCreate, TrackerOpAdd, TrackerOpUpdate, TrackerOpDelete}
	if want := []TrackerOp{"describe", "get", "list", "report", "create", "add", "update", "delete"}; !slices.Equal(ops, want) {
		t.Fatalf("ops = %v", ops)
	}
	want := []TrackerErrorKind{"not_found", "credential_refused", "rate_limited", "unreachable", "unsupported", "moved", "invalid", "unknown_state", "transition_refused"}
	if got := AllTrackerErrorKinds(); !slices.Equal(got, want) {
		t.Fatalf("kinds = %v", got)
	}
	if got := (&TrackerError{Kind: TrackerErrorMoved, Message: "gone"}).Error(); !strings.Contains(got, "moved") || !strings.Contains(got, "gone") {
		t.Fatalf("Error() = %q", got)
	}
}

func TestTrackerRequestWritesOnlyItsOperationsFields(t *testing.T) {
	t.Parallel()
	empty := ""
	body := "text"
	for _, c := range []struct {
		name string
		req  TrackerRequest
		want string
	}{
		{"describe", TrackerRequest{Version: 1, Op: TrackerOpDescribe}, `{"version":1,"op":"describe"}`},
		{"get", TrackerRequest{Version: 1, Op: TrackerOpGet, Key: "K-1"}, `{"version":1,"op":"get","key":"K-1"}`},
		{"list", TrackerRequest{Version: 1, Op: TrackerOpList, States: []string{"open"}}, `{"version":1,"op":"list","states":["open"]}`},
		{"report", TrackerRequest{Version: 1, Op: TrackerOpReport, Key: "K-1", ID: "r1", Comment: "hi",
			Move: &TrackerMove{To: "done", Expected: "open"}},
			`{"version":1,"op":"report","key":"K-1","id":"r1","comment":"hi","move":{"to":"done","expected":"open"}}`},
		{"create", TrackerRequest{Version: 1, Op: TrackerOpCreate, ID: "c1", Title: "T", Body: &body, State: "open",
			Labels: []string{"a"}, DependsOn: []string{"K-2"}, Type: "task", Parent: "K-0"},
			`{"version":1,"op":"create","id":"c1","title":"T","body":"text","state":"open","labels":["a"],"depends_on":["K-2"],"type":"task","parent":"K-0"}`},
		{"add", TrackerRequest{Version: 1, Op: TrackerOpAdd, ID: "a1", Title: "T", Body: &body, State: "open", Labels: []string{"a"}},
			`{"version":1,"op":"add","id":"a1","title":"T","body":"text","state":"open","labels":["a"]}`},
		{"update with expected", TrackerRequest{Version: 1, Op: TrackerOpUpdate, Key: "K-1", State: "done", Expected: "open"},
			`{"version":1,"op":"update","key":"K-1","state":"done","expected":"open"}`},
		{"update comment", TrackerRequest{Version: 1, Op: TrackerOpUpdate, Key: "K-1", ID: "c1", Comment: "hi"},
			`{"version":1,"op":"update","key":"K-1","id":"c1","comment":"hi"}`},
		{"delete", TrackerRequest{Version: 1, Op: TrackerOpDelete, Key: "K-1"}, `{"version":1,"op":"delete","key":"K-1"}`},
		{"create empty body", TrackerRequest{Version: 1, Op: TrackerOpCreate, ID: "c1", Title: "T", Body: &empty},
			`{"version":1,"op":"create","id":"c1","title":"T","body":""}`},
	} {
		got, err := json.Marshal(c.req)
		if err != nil || string(got) != c.want {
			t.Fatalf("%s: got %s, %v; want %s", c.name, got, err, c.want)
		}
		var back TrackerRequest
		if err := decodeStrict(c.want, &back); err != nil || !reflect.DeepEqual(back, c.req) {
			t.Fatalf("%s: decode %+v, %v", c.name, back, err)
		}
	}
}

func TestTrackerAnswerWritesOnlyItsOperationsFields(t *testing.T) {
	t.Parallel()
	item := TrackerWireItem{Ref: "r", Key: "K-1", Title: "T", Body: "", State: "open"}
	const itemJSON = `{"ref":"r","key":"K-1","title":"T","body":"","state":"open"}`
	for _, c := range []struct {
		name string
		ans  TrackerAnswer
		want string
	}{
		{"describe", TrackerAnswer{Version: 1, Op: TrackerOpDescribe, Versions: []int{1}, Tracker: "fake",
			Fields: []string{"title"}, Can: &TrackerCan{Comment: true}, Public: "unknown"},
			`{"version":1,"op":"describe","versions":[1],"tracker":"fake","fields":["title"],"can":{"comment":true,"move":false,"create":false},"public":"unknown"}`},
		{"get", TrackerAnswer{Version: 1, Op: TrackerOpGet, Item: &item}, `{"version":1,"op":"get","item":` + itemJSON + `}`},
		{"list", TrackerAnswer{Version: 1, Op: TrackerOpList, Items: []TrackerWireItem{item}}, `{"version":1,"op":"list","items":[` + itemJSON + `]}`},
		{"list empty", TrackerAnswer{Version: 1, Op: TrackerOpList, Items: []TrackerWireItem{}}, `{"version":1,"op":"list","items":[]}`},
		{"report", TrackerAnswer{Version: 1, Op: TrackerOpReport}, `{"version":1,"op":"report"}`},
		{"create", TrackerAnswer{Version: 1, Op: TrackerOpCreate, Item: &item}, `{"version":1,"op":"create","item":` + itemJSON + `}`},
		{"add", TrackerAnswer{Version: 1, Op: TrackerOpAdd, Item: &item}, `{"version":1,"op":"add","item":` + itemJSON + `}`},
		{"update", TrackerAnswer{Version: 1, Op: TrackerOpUpdate}, `{"version":1,"op":"update"}`},
		{"delete", TrackerAnswer{Version: 1, Op: TrackerOpDelete}, `{"version":1,"op":"delete"}`},
		{"unknown_state with states", TrackerAnswer{Version: 1, Op: TrackerOpUpdate, Error: &TrackerError{Kind: TrackerErrorUnknownState, Message: "m", States: []string{"open", "done"}}},
			`{"version":1,"op":"update","error":{"kind":"unknown_state","message":"m","states":["open","done"]}}`},
		{"unknown_state without states", TrackerAnswer{Version: 1, Op: TrackerOpUpdate, Error: &TrackerError{Kind: TrackerErrorUnknownState, Message: "m"}},
			`{"version":1,"op":"update","error":{"kind":"unknown_state","message":"m"}}`},
		{"error", TrackerAnswer{Version: 1, Op: TrackerOpReport, Error: &TrackerError{Kind: TrackerErrorMoved, Message: "m", State: "done"}},
			`{"version":1,"op":"report","error":{"kind":"moved","message":"m","state":"done"}}`},
	} {
		got, err := json.Marshal(c.ans)
		if err != nil || string(got) != c.want {
			t.Fatalf("%s: got %s, %v; want %s", c.name, got, err, c.want)
		}
		var back TrackerAnswer
		if err := decodeStrict(c.want, &back); err != nil || !reflect.DeepEqual(back, c.ans) {
			t.Fatalf("%s: decode %+v, %v", c.name, back, err)
		}
	}
}

func TestTrackerAnswerRefusesStage(t *testing.T) {
	t.Parallel()
	in := `{"version":1,"op":"get","item":{"ref":"r","key":"K","title":"T","body":"","state":"open","stage":"ready"}}`
	var a TrackerAnswer
	err := decodeStrict(in, &a)
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("err = %v", err)
	}
}

func TestTrackerRequestWritesItsTarget(t *testing.T) {
	t.Parallel()
	if n := reflect.TypeOf(TrackerTarget{}).NumField(); n != 2 {
		t.Fatalf("TrackerTarget has %d fields, want 2", n)
	}
	body := "text"
	full := func() *TrackerTarget {
		return &TrackerTarget{Scope: "acme/shop", URL: "https://api.github.com"}
	}
	const fullJSON = `,"target":{"scope":"acme/shop","url":"https://api.github.com"}}`
	for _, c := range []struct {
		name string
		req  TrackerRequest
		want string
	}{
		{"describe", TrackerRequest{Version: 1, Op: TrackerOpDescribe, Target: full()}, `{"version":1,"op":"describe"` + fullJSON},
		{"get", TrackerRequest{Version: 1, Op: TrackerOpGet, Key: "K-1", Target: full()}, `{"version":1,"op":"get","key":"K-1"` + fullJSON},
		{"list", TrackerRequest{Version: 1, Op: TrackerOpList, States: []string{"open"}, Target: full()}, `{"version":1,"op":"list","states":["open"]` + fullJSON},
		{"report", TrackerRequest{Version: 1, Op: TrackerOpReport, Key: "K-1", ID: "r1", Comment: "hi",
			Move: &TrackerMove{To: "done", Expected: "open"}, Target: full()},
			`{"version":1,"op":"report","key":"K-1","id":"r1","comment":"hi","move":{"to":"done","expected":"open"}` + fullJSON},
		{"create", TrackerRequest{Version: 1, Op: TrackerOpCreate, ID: "c1", Title: "T", Body: &body, State: "open",
			Labels: []string{"a"}, DependsOn: []string{"K-2"}, Type: "task", Parent: "K-0", Target: full()},
			`{"version":1,"op":"create","id":"c1","title":"T","body":"text","state":"open","labels":["a"],"depends_on":["K-2"],"type":"task","parent":"K-0"` + fullJSON},
		{"get scope only", TrackerRequest{Version: 1, Op: TrackerOpGet, Key: "K-1", Target: &TrackerTarget{Scope: "acme/shop"}},
			`{"version":1,"op":"get","key":"K-1","target":{"scope":"acme/shop"}}`},
		{"get url only", TrackerRequest{Version: 1, Op: TrackerOpGet, Key: "K-1", Target: &TrackerTarget{URL: "https://api.github.com"}},
			`{"version":1,"op":"get","key":"K-1","target":{"url":"https://api.github.com"}}`},
		{"describe empty target", TrackerRequest{Version: 1, Op: TrackerOpDescribe, Target: &TrackerTarget{}},
			`{"version":1,"op":"describe","target":{}}`},
	} {
		got, err := json.Marshal(c.req)
		if err != nil || string(got) != c.want {
			t.Fatalf("%s: got %s, %v; want %s", c.name, got, err, c.want)
		}
		var back TrackerRequest
		if err := decodeStrict(c.want, &back); err != nil || !reflect.DeepEqual(back, c.req) {
			t.Fatalf("%s: decode %+v, %v", c.name, back, err)
		}
	}
}

func TestTrackerTokenEnv(t *testing.T) {
	t.Parallel()
	if TrackerTokenEnv != "YGG_TRACKER_TOKEN" {
		t.Fatalf("TrackerTokenEnv = %q", TrackerTokenEnv)
	}
}
