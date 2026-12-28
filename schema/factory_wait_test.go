package schema

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// wait: says how long a stopped run waits; a config with none is told apart from one that says 0.
func TestFactoryNamesHowLongARunWaits(t *testing.T) {
	if f, err := ParseFactory("factory.yaml", []byte(factoryHead), ad); err != nil || f.Wait != nil {
		t.Fatalf("a config with no wait = %+v, %v; want no wait", f, err)
	}
	for value, want := range map[string]time.Duration{
		`0`: 0, `"0"`: 0, `12h`: 12 * time.Hour, `90m`: 90 * time.Minute, `45s`: 45 * time.Second, `500ms`: 500 * time.Millisecond,
	} {
		f, err := ParseFactory("factory.yaml", []byte(factoryHead+"wait: "+value+"\n"), ad)
		if err != nil || f.Wait == nil || time.Duration(*f.Wait) != want {
			t.Errorf("wait: %s gave %v; want %s", value, err, want)
		}
	}
	for name, value := range map[string]string{
		"negative":         `-1h`,
		"a negative zero":  `-0s`,
		"a word":           `forever`,
		"none":             `none`,
		"no unit":          `12`,
		"a fraction":       `1.5h`,
		"two units":        `1h30m`,
		"an empty string":  `""`,
		"nothing":          ``,
		"beyond the range": `9999999999h`,
	} {
		_, err := ParseFactory("factory.yaml", []byte(factoryHead+"wait: "+value+"\n"), ad)
		if err == nil || strings.Contains(err.Error(), "no complete budget caps") {
			t.Errorf("%s: ParseFactory() = %v; want a refusal of wait", name, err)
		}
	}
}

// waiting.until says until when a process waits for the answer.
func TestRunViewWaitingUntil(t *testing.T) {
	const since = `"since": "2026-12-09T10:04:00Z",`
	if !strings.Contains(settledRunView, `"gate": "plan", `+since) {
		t.Fatal("settledRunView has no waiting gate")
	}
	with := func(until string) string {
		return strings.Replace(settledRunView, `"gate": "plan", `+since, `"gate": "plan", `+since+` "until": `+until+`,`, 1)
	}
	old, err := Decode[RunView](ContractRunView, []byte(settledRunView))
	if err != nil || old.Waiting.Until != nil {
		t.Fatalf("a view with no until = %+v, %v", old.Waiting, err)
	}
	got, err := Decode[RunView](ContractRunView, []byte(with(`"2026-12-09T22:04:00Z"`)))
	want := time.Date(2026, 12, 9, 22, 4, 0, 0, time.UTC)
	if err != nil || got.Waiting.Until == nil || !got.Waiting.Until.Equal(want) {
		t.Fatalf("Decode = %+v, %v; want until %s", got.Waiting, err, want)
	}
	for name, v := range map[string]RunView{"with": got, "without": old} {
		out, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if has := strings.Contains(string(out), `"until"`); has != (name == "with") {
			t.Errorf("%s: encoded as %s", name, out)
		}
		if err := Validate(ContractRunView, out); err != nil {
			t.Errorf("%s: Validate of the re-encoded view = %v", name, err)
		}
	}
	for name, until := range map[string]string{"a word": `"tomorrow"`, "no zone": `"2026-12-09T22:04:00"`, "a number": `3600`} {
		if err := Validate(ContractRunView, []byte(with(until))); err == nil {
			t.Errorf("until as %s: Validate = nil; want an error", name)
		}
	}
}
