package schema

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// An answer's line holds what the answer was bound to, and no other line does (change a-run-that-waits R3).
func TestAnAnswerCarriesWhatWasSeen(t *testing.T) {
	sha := strings.Repeat("a", 64)
	seen := &gungnir.Seen{Code: "4f0c9a2e", Given: sha, Shown: []gungnir.SeenItem{
		{Kind: gungnir.SeenGateFile, Name: "gates/design-1.md", Hash: sha},
		{Kind: gungnir.SeenOutput, Name: "outputs/design.json", Hash: sha},
		{Kind: gungnir.SeenFile, Name: "docs/changes/x/proposal.md", Hash: sha},
		{Kind: gungnir.SeenCommit, Name: "repos/api", Hash: strings.Repeat("b", 40)},
	}}
	for _, name := range gungnir.Events() {
		e := event(name)
		e.Verdict, e.Seen = "pass", seen
		if strings.HasPrefix(string(name), "part_") {
			e.Repository = "repos/api"
		}
		line, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(line), `"ygg.gate.seen":{"code":"4f0c9a2e"`) {
			t.Fatalf("%s: the line lacks ygg.gate.seen: %s", name, line)
		}
		answer := name == gungnir.EventGateApproved || name == gungnir.EventGateRejected
		if err := ValidateEvent(line); (err == nil) != answer {
			t.Errorf("%s with what was seen: ValidateEvent() = %v, want it taken: %v", name, err, answer)
		}
	}

	e := event(gungnir.EventGateApproved)
	plain, _ := json.Marshal(e)
	if strings.Contains(string(plain), "ygg.gate.seen") {
		t.Errorf("a line with nothing seen writes the key: %s", plain)
	}
	if err := ValidateEvent(plain); err != nil {
		t.Errorf("an answer of an older ygg: %v", err)
	}
	e.Seen = seen
	good, _ := json.Marshal(e)
	item := `{"kind":"gate_file","name":"gates/design-1.md","hash":"` + sha + `"}`
	for what, change := range map[string][2]string{
		"a code of 7 digits":      {`"code":"4f0c9a2e"`, `"code":"4f0c9a2"`},
		"a code that is no hex":   {`"code":"4f0c9a2e"`, `"code":"4f0c9a2g"`},
		"no code":                 {`"code":"4f0c9a2e",`, ``},
		"no hash of what given":   {`,"given":"` + sha + `"`, ``},
		"a short hash of given":   {`"given":"` + sha + `"`, `"given":"abc"`},
		"an unknown key":          {`"code":`, `"login":"sam","code":`},
		"an unknown kind":         {`"kind":"gate_file"`, `"kind":"screen"`},
		"an item with no name":    {`"name":"gates/design-1.md"`, `"name":""`},
		"an item with no hash":    {item, `{"kind":"gate_file","name":"gates/design-1.md"}`},
		"an item with a bad hash": {item, `{"kind":"gate_file","name":"gates/design-1.md","hash":"xyz"}`},
		"an item with a person":   {`"kind":"gate_file",`, `"kind":"gate_file","person":"sam",`},
	} {
		bad := strings.Replace(string(good), change[0], change[1], 1)
		if bad == string(good) {
			t.Fatalf("%s: the line did not change", what)
		}
		if err := ValidateEvent([]byte(bad)); err == nil {
			t.Errorf("%s passes: %s", what, bad)
		}
	}
	nothing := e
	nothing.Seen = &gungnir.Seen{Code: seen.Code, Given: sha}
	line, _ := json.Marshal(nothing)
	if err := ValidateEvent(line); err == nil {
		t.Errorf("nothing shown passes: %s", line)
	}
}

// The view gives the code of the stop, for the page to send back (change a-run-that-waits R4).
func TestTheViewTakesTheStopsCode(t *testing.T) {
	with := strings.Replace(settledRunView, `"waiting": {`, `"waiting": {"seen": "4f0c9a2e", `, 1)
	got, err := Decode[RunView](ContractRunView, []byte(with))
	if err != nil {
		t.Fatalf("Decode(seen) = %v", err)
	}
	if got.Waiting.Seen != "4f0c9a2e" {
		t.Errorf("waiting = %+v", got.Waiting)
	}
	out, _ := json.Marshal(RunViewWaiting{})
	if strings.Contains(string(out), "seen") {
		t.Errorf("a waiting with no code writes the key: %s", out)
	}
	if err := Validate(ContractRunView, []byte(strings.Replace(with, `"4f0c9a2e"`, `"latest"`, 1))); err == nil {
		t.Error("a code that is no code passes")
	}
}
