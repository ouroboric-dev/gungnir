package schema

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// An answer's line holds what the answer was bound to (change a-run-that-waits R3). An answer at part-done can leave
// the run there and write only part_merged and part_live lines, so those may hold it too. No other line does.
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
		answer := slices.Contains([]gungnir.EventName{gungnir.EventGateApproved, gungnir.EventGateRejected,
			gungnir.EventPartMerged, gungnir.EventPartLive}, name)
		if err := ValidateEvent(line); (err == nil) != answer {
			t.Errorf("%s with what was seen: ValidateEvent() = %v, want it taken: %v", name, err, answer)
		}
		// May, not must: each of those lines is written without an answer too.
		e.Seen = nil
		if line, err = json.Marshal(e); err != nil {
			t.Fatal(err)
		}
		if err := ValidateEvent(line); answer && err != nil {
			t.Errorf("%s with nothing seen: ValidateEvent() = %v", name, err)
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

// goodSeenLine is a gate_approved line that holds one item of each kind, as JSON to change by hand.
func goodSeenLine(t *testing.T, items ...gungnir.SeenItem) string {
	t.Helper()
	e := event(gungnir.EventGateApproved)
	e.Seen = &gungnir.Seen{Code: "4f0c9a2e", Given: strings.Repeat("a", 64), Shown: items}
	line, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return string(line)
}

// A name is a path inside the run folder or the project: it leads nowhere else, on any system.
func TestASeenNameStaysInside(t *testing.T) {
	for name, want := range map[string]bool{
		".":                      true,
		".github/x.yml":          true,
		"docs/a..b/ui.html":      true,
		"..x/y":                  true,
		"x/y..":                  true,
		"a~b/c~":                 true,
		"docs/a file é.md":       true,
		"/etc/made-up":           false,
		"~/made-up":              false,
		"~made-up/x":             false,
		"..":                     false,
		"../made-up":             false,
		"docs/../made-up":        false,
		"docs/..":                false,
		`docs\made-up`:           false,
		`\\host\made-up`:         false,
		"docs/made\nup":          false,
		"docs/made\tup":          false,
		"docs/made\x00up":        false,
		"docs/made\x1fup":        false,
		"docs/made\x7fup":        false,
		"docs/made-up\n":         false,
		"gates/design-1.md\r\n.": false,
	} {
		line := goodSeenLine(t, gungnir.SeenItem{Kind: gungnir.SeenFile, Name: name, Hash: strings.Repeat("a", 64)})
		if err := ValidateEvent([]byte(line)); (err == nil) != want {
			t.Errorf("the name %q: ValidateEvent() = %v, want it taken: %v", name, err, want)
		}
	}
}

// Only a commit is named by 40 digits: a file's hash is a SHA-256, and a commit's is one of git's two.
func TestASeenHashFitsItsKind(t *testing.T) {
	for _, kind := range []gungnir.SeenKind{gungnir.SeenGateFile, gungnir.SeenOutput, gungnir.SeenFile, gungnir.SeenCommit} {
		for _, digits := range []int{39, 40, 41, 50, 63, 64, 65} {
			line := goodSeenLine(t, gungnir.SeenItem{Kind: kind, Name: "made-up", Hash: strings.Repeat("a", digits)})
			want := digits == 64 || digits == 40 && kind == gungnir.SeenCommit
			if err := ValidateEvent([]byte(line)); (err == nil) != want {
				t.Errorf("a %s with %d digits: ValidateEvent() = %v, want it taken: %v", kind, digits, err, want)
			}
		}
	}
}

// What an answer must hold, and nothing in its place.
func TestSeenHoldsAllItsParts(t *testing.T) {
	sha := strings.Repeat("a", 64)
	good := goodSeenLine(t, gungnir.SeenItem{Kind: gungnir.SeenGateFile, Name: "gates/design-1.md", Hash: sha})
	item := `{"kind":"gate_file","name":"gates/design-1.md","hash":"` + sha + `"}`
	for what, change := range map[string][2]string{
		"an empty list of what was shown": {`"shown":[` + item + `]`, `"shown":[]`},
		"no list of what was shown":       {`"shown":[` + item + `],`, ``},
		"an item with no kind":            {`"kind":"gate_file",`, ``},
		"a given of 40 digits":            {`"given":"` + sha + `"`, `"given":"` + sha[:40] + `"`},
	} {
		bad := strings.Replace(good, change[0], change[1], 1)
		if bad == good {
			t.Fatalf("%s: the line did not change", what)
		}
		if err := ValidateEvent([]byte(bad)); err == nil {
			t.Errorf("%s passes: %s", what, bad)
		}
	}

	// The schema takes the kinds that Go names, and no further one.
	data, err := os.ReadFile("ledger-event.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs struct {
			Seen struct {
				Properties struct {
					Shown struct {
						Items struct {
							Properties struct {
								Kind struct {
									Enum []gungnir.SeenKind `json:"enum"`
								} `json:"kind"`
							} `json:"properties"`
						} `json:"items"`
					} `json:"shown"`
				} `json:"properties"`
			} `json:"seen"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	want := []gungnir.SeenKind{gungnir.SeenGateFile, gungnir.SeenOutput, gungnir.SeenFile, gungnir.SeenCommit}
	if got := doc.Defs.Seen.Properties.Shown.Items.Properties.Kind.Enum; !slices.Equal(got, want) {
		t.Errorf("the schema's kinds = %q, want %q", got, want)
	}
}
