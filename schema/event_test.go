package schema

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir"
)

const zeros = "0000000000000000000000000000000000000000000000000000000000000000"

func event(name gungnir.EventName) gungnir.Event {
	return gungnir.Event{Schema: gungnir.LedgerSchema, Seq: 1, Time: time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC),
		Run: "20261015-090000-a1b2c3", Name: name, Prev: zeros}
}

func TestEventsUseOTelNames(t *testing.T) {
	e := event(gungnir.EventNodeFinished).WithUsage(gungnir.Usage{InTok: 1200, OutTok: 300, CacheTok: 900, Turns: 4, CostUSD: 0.02})
	e.Node, e.Attempt, e.Role, e.Model, e.Adapter = "design", 1, "planner", "none", "scripted"
	line, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"gen_ai.usage.input_tokens":1200`, `"gen_ai.usage.output_tokens":300`,
		`"gen_ai.usage.cache_read.input_tokens":900`, `"gen_ai.request.model":"none"`, `"gen_ai.agent.name":"planner"`} {
		if !strings.Contains(string(line), key) {
			t.Errorf("line lacks %s:\n%s", key, line)
		}
	}
	if err := ValidateEvent(line); err != nil {
		t.Errorf("ValidateEvent() = %v", err)
	}
}

func TestEventCarriesCompactions(t *testing.T) {
	with, _ := json.Marshal(event(gungnir.EventNodeFinished).WithUsage(gungnir.Usage{Turns: 4, Compactions: 2}))
	if !strings.Contains(string(with), `"ygg.usage.compactions":2`) {
		t.Errorf("line lacks ygg.usage.compactions:\n%s", with)
	}
	if err := ValidateEvent(with); err != nil {
		t.Errorf("ValidateEvent() = %v", err)
	}
	without, _ := json.Marshal(event(gungnir.EventNodeFinished).WithUsage(gungnir.Usage{Turns: 4}))
	if strings.Contains(string(without), "compactions") {
		t.Errorf("an event without compactions encodes %s", without)
	}
	neg := strings.Replace(string(with), `"ygg.usage.compactions":2`, `"ygg.usage.compactions":-1`, 1)
	if err := ValidateEvent([]byte(neg)); err == nil {
		t.Error("negative compactions: ValidateEvent() = nil")
	}
}

func TestLedgerEventSchema(t *testing.T) {
	for _, n := range gungnir.Events() {
		e := event(n)
		if strings.HasPrefix(string(n), "part_") {
			e.Repository = "repos/api"
		}
		if n == gungnir.EventSmallRequest {
			e = smallRequest() // it needs a place and a result
		}
		line, _ := json.Marshal(e)
		if err := ValidateEvent(line); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	bad := map[string]string{
		"an unknown event": strings.Replace(mustJSON(t, event(gungnir.EventRunStarted)), `"run_started"`, `"run_exploded"`, 1),
		"no prev":          strings.Replace(mustJSON(t, event(gungnir.EventRunStarted)), `,"prev":"`+zeros+`"`, "", 1),
		"a short prev":     strings.Replace(mustJSON(t, event(gungnir.EventRunStarted)), zeros, "abc", 1),
		"an unknown field": strings.Replace(mustJSON(t, event(gungnir.EventRunStarted)), `{`, `{"tokens":5,`, 1),
		"a path as run id": strings.Replace(mustJSON(t, event(gungnir.EventRunStarted)), "20261015-090000-a1b2c3", "../x", 1),
		"not JSON":         `{"schema":`,
	}
	for name, line := range bad {
		if err := ValidateEvent([]byte(line)); err == nil {
			t.Errorf("%s: ValidateEvent() = nil", name)
		}
	}
}

func TestParseFindingRefusesMalformedFindings(t *testing.T) {
	good := `{"id":"F1","source":"reviewer-spec","severity":"major","location":"api/auth.go:42","claim":"no throttle","status":"open"}`
	if _, err := ParseFinding([]byte(good)); err != nil {
		t.Fatalf("good finding: %v", err)
	}
	for name, s := range map[string]string{
		"no location":         `{"id":"F1","source":"r","severity":"major","claim":"c","status":"open"}`,
		"fixed without proof": `{"id":"F1","source":"r","severity":"major","location":"a.go:1","claim":"c","status":"fixed"}`,
		"free text":           `the code looks fine`,
		"an empty object":     `{}`,
	} {
		if _, err := ParseFinding([]byte(s)); err == nil {
			t.Errorf("%s: ParseFinding() = nil error", name)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRepoCreatedIsAnEvent(t *testing.T) {
	if !slices.Contains(gungnir.Events(), gungnir.EventRepoCreated) || gungnir.EventRepoCreated != "repo_created" {
		t.Error("repo_created isn't a ledger event")
	}
}

func TestSandboxEvents(t *testing.T) {
	for name, e := range map[string]gungnir.EventName{"sandbox_up": gungnir.EventSandboxUp, "sandbox_down": gungnir.EventSandboxDown} {
		if string(e) != name || !slices.Contains(gungnir.Events(), e) {
			t.Errorf("%s isn't a ledger event", name)
		}
		line, _ := json.Marshal(event(e))
		if err := ValidateEvent(line); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRetryPauseAndFindingEvents(t *testing.T) {
	for name, n := range map[string]gungnir.EventName{"retry": gungnir.EventRetry, "run_paused": gungnir.EventRunPaused,
		"finding_raised": gungnir.EventFindingRaised, "finding_closed": gungnir.EventFindingClosed, "finding_reopened": gungnir.EventFindingReopened} {
		if string(n) != name || !slices.Contains(gungnir.Events(), n) {
			t.Errorf("%s isn't a ledger event", name)
		}
	}
	e := event(gungnir.EventFindingClosed)
	e.Node, e.FindingID, e.FindingSource, e.FindingSeverity, e.FindingAttempts, e.FindingReopens = "build", "check-test", "test", "blocker", 3, 1
	line := mustJSON(t, e)
	for _, key := range []string{`"ygg.finding.id":"check-test"`, `"ygg.finding.source":"test"`, `"ygg.finding.severity":"blocker"`,
		`"ygg.finding.attempts":3`, `"ygg.finding.reopens":1`} {
		if !strings.Contains(line, key) {
			t.Errorf("line lacks %s:\n%s", key, line)
		}
	}
	if err := ValidateEvent([]byte(line)); err != nil {
		t.Errorf("ValidateEvent() = %v", err)
	}
	bad := strings.Replace(line, `"blocker"`, `"critical"`, 1)
	if err := ValidateEvent([]byte(bad)); err == nil {
		t.Error("a finding with severity critical: ValidateEvent() = nil")
	}
}

// A given-up task that the operator takes up again (ygg run retry, spec §7.3): the task, the reason as the note and
// the tasks that became todo as the result.
func TestTaskRetriedIsAnEvent(t *testing.T) {
	if !slices.Contains(gungnir.Events(), gungnir.EventTaskRetried) || gungnir.EventTaskRetried != "task_retried" {
		t.Error("task_retried isn't a ledger event")
	}
	e := event(gungnir.EventTaskRetried)
	e.Task, e.Note, e.Result = "gallery-t001", "the realm's rule on the bucket wins", "gallery-t001 gallery-t002 gallery-t003"
	line := mustJSON(t, e)
	for _, key := range []string{`"event":"task_retried"`, `"ygg.task.id":"gallery-t001"`,
		`"ygg.result":"gallery-t001 gallery-t002 gallery-t003"`} {
		if !strings.Contains(line, key) {
			t.Errorf("line lacks %s:\n%s", key, line)
		}
	}
	if err := ValidateEvent([]byte(line)); err != nil {
		t.Errorf("ValidateEvent() = %v", err)
	}
}

// The lines of a part (change changes-across-repositories): the repository on each, the commit where there is one, and
// the login name of the person who answered in a field of its own, so that no report takes it with a note.
func TestTheLedgerTakesPartDoneAndItsLines(t *testing.T) {
	for name, want := range map[gungnir.EventName]string{gungnir.EventPartDelivered: "part_delivered",
		gungnir.EventPartMerged: "part_merged", gungnir.EventPartLive: "part_live"} {
		if !slices.Contains(gungnir.Events(), name) || string(name) != want {
			t.Errorf("the event %q is not in Events() as %q", name, want)
		}
		e := event(name)
		e.Repository, e.Login, e.Commit = "repos/api", "sam", strings.Repeat("a", 40)
		keys := []string{`"ygg.part.repository":"repos/api"`, `"ygg.person.login":"sam"`}
		if name == gungnir.EventPartDelivered { // no person answers there
			e.Login, keys = "", keys[:1]
		}
		line, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateEvent(line); err != nil {
			t.Errorf("%s: %v", want, err)
		}
		for _, key := range keys {
			if !strings.Contains(string(line), key) {
				t.Errorf("%s: %s has no %s", want, line, key)
			}
			empty := strings.Replace(string(line), key, key[:strings.Index(key, ":")]+`:""`, 1)
			if err := ValidateEvent([]byte(empty)); err == nil {
				t.Errorf("%s: an empty value passes: %s", want, empty)
			}
		}
	}
	// The login name is only on a line where a person answered, and a line of a part says which part.
	for _, name := range gungnir.Events() {
		e := event(name)
		e.Verdict = "pass"
		e.Repository, e.Login = "repos/api", "sam"
		line, _ := json.Marshal(e)
		answered := slices.Contains([]gungnir.EventName{gungnir.EventGateApproved, gungnir.EventPartMerged, gungnir.EventPartLive}, name)
		if err := ValidateEvent(line); (err == nil) != answered {
			t.Errorf("%s with a login name: ValidateEvent() = %v, want it taken: %v", name, err, answered)
		}
		e.Repository, e.Login = "", ""
		if name == gungnir.EventSmallRequest {
			e = smallRequest() // it needs a place and a result
		}
		line, _ = json.Marshal(e)
		part := strings.HasPrefix(string(name), "part_")
		if err := ValidateEvent(line); (err != nil) != part {
			t.Errorf("%s with no repository: ValidateEvent() = %v, want it refused: %v", name, err, part)
		}
	}
	plain, _ := json.Marshal(event(gungnir.EventRunStarted))
	if strings.Contains(string(plain), "ygg.part") || strings.Contains(string(plain), "ygg.person") {
		t.Errorf("a line of no part writes the keys: %s", plain)
	}
}
