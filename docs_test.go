package gungnir

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The architecture page names the contract of the grader, routing and dependency work: every event it added,
// the node, the factory block, the two files, and the pack block. A new event of these kinds with no line in
// the page fails here.
func TestTheArchitecturePageNamesTheGraderContract(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, e := range []EventName{EventGradeStarted, EventGradeFinished, EventGradeRefused, EventRoutingIndexBuilt,
		EventPointerContractChecked, EventDepsChecked, EventDepsBump} {
		if !strings.Contains(page, string(e)) {
			t.Errorf("docs/architecture.md does not name the event %s", e)
		}
	}
	for _, want := range []string{"`grade` node", "`grader:`", "score.json", "ygg.score/v1", "manifest.json", "ygg.suite/v1", "`routing` block", "pointer-contract", "memory: none"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
}

// The architecture page names the graph's schema version, the project's graph pin, the graph store and the
// test of a graph pack.
func TestTheArchitecturePageNamesTheGraphPins(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{"`schema: 2`", "`graph_version`", "`graphs:`", "`HoldsRecipe`"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
}

// The architecture page names what `ygg view metrics` reads from the ledger: a new field of that kind with no line in
// the page fails here.
func TestTheArchitecturePageNamesWhatMetricsReads(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{string(EventDisputeIgnored), "ygg.finding.origin", "ygg.routing.bench", "ygg.routing.baseline", "ygg.routing.threshold", "ygg.factory.version"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
}

func TestTheArchitecturePageNamesTheTrackerAndTheBoard(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`Tracker`", "`Board`", "`Card`", "`Column`"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
}

func TestTheArchitecturePageNamesTheTrackerItemAndProtocol(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{"`TrackerItem`", "`tracker-item.schema.json`", "`TrackerRequest`", "`TrackerAnswer`",
		"`TrackerError`", "`tracker-protocol.schema.json`", "`TrackerStages`", "`tracker-stages.schema.json`",
		"`Apply`", "`schema.Adapters`", "credential_refused", "describe, get, list, add, update and delete",
		"unknown_state", "transition_refused"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
	if strings.Contains(page, "report and create") {
		t.Error("docs/architecture.md still names the operations report and create")
	}
	old := "- Defines `Tracker`, and the `Board`, `Card` and `Column` it returns: six columns in reading order, a board that is\n" +
		"  checked (no unknown column, no task twice, a blocked card says why).\n"
	at := strings.Index(page, old)
	if at < 0 {
		t.Fatal("docs/architecture.md lost the Tracker bullet")
	}
	rest := page[at+len(old):]
	if !strings.HasPrefix(rest, "- Defines the tracker work item") {
		t.Error("the tracker item bullet does not come directly after the Tracker bullet")
	}
}

func TestTheArchitecturePageSaysWhatTheDollarCapsCount(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "`Usage.BilledUSD`") {
		t.Error("docs/architecture.md does not mention `Usage.BilledUSD`")
	}
}

// The architecture page names the optional target of a tracker request.
func TestArchitectureNamesTheTrackerTarget(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{"TrackerTarget", "`target`", "`scope`", "`url`", "a credential is never part of a"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
}

func TestTheArchitecturePageNamesTheTrackerAdapterSuite(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{"`trackertest`", "`Setup`", "`YGG_TRACKER_TOKEN`", "`ErrUnsupported`",
		"describe", "required-fields", "list-pages", "write-refused", "update-moved", "update-once",
		"update-edit", "add-once", "delete", "errors/not_found", "errors/credential_refused", "errors/rate_limited",
		"errors/unreachable", "errors/unknown_state", "errors/transition_refused",
		"credential-redirect", "hostile-body", "read-after-write", "credential-not-in-output", "abilities",
		"`FaultTransitionRefused`"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
	for _, old := range []string{"report-once", "create-once", "move-skipped"} {
		if strings.Contains(page, old) {
			t.Errorf("docs/architecture.md still mentions %q", old)
		}
	}
	end := "These are not the agent adapters of `schema.Adapters` and package `agent`.\n"
	at := strings.Index(page, end)
	if at < 0 {
		t.Fatal("docs/architecture.md lost the tracker item and protocol bullet")
	}
	if !strings.HasPrefix(page[at+len(end):], "- Holds the tracker adapter suite") {
		t.Error("the tracker adapter suite bullet does not come directly after the tracker item and protocol bullet")
	}
}

func TestTheArchitecturePageNamesTheTrackerConfigBlocks(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{"`UmbrellaTracker`", "`FactoryTracker`", "`TrackerTokenEnv`", "`token_env`", "`moves`",
		"`TrackerStages.Check`"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
	start := strings.Index(page, "- Holds the tracker adapter suite")
	if start < 0 {
		t.Fatal("docs/architecture.md lost the tracker adapter suite bullet")
	}
	rest := page[start:]
	lines := strings.SplitAfter(rest, "\n")
	n := len(lines[0])
	for _, l := range lines[1:] {
		if !strings.HasPrefix(l, "  ") {
			break
		}
		n += len(l)
	}
	next := rest[n:]
	if !strings.HasPrefix(next, "- ") || !strings.Contains(strings.SplitAfter(next, "\n- ")[0], "`UmbrellaTracker`") {
		t.Error("the tracker config bullet does not come directly after the tracker adapter suite bullet")
	}
}

// The architecture page describes the pack's standalone block and the view of it.
func TestArchitectureNamesThePackStandaloneBlock(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{"leaf.standalone", "Pack.Standalone", "commands"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
}

// The architecture page names what version 2 of the tracker protocol adds (beads-adapter-container T002).
func TestTheArchitecturePageNamesVersion2OfTheTrackerProtocol(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{"`TrackerProtocolVersionSettings`", "`settings`", "`TrackerSettingRun`", "`TrackerRunContainer`",
		"`not_sent`", "`stale`", "`as_of`", "version-refused", "settings-refused", "not-sent", "stale-read",
		"`SettingsSetup`", "`FaultNotSent`", "`FaultStale`"} {
		if !strings.Contains(page, want) {
			t.Errorf("docs/architecture.md does not mention %q", want)
		}
	}
}

// The architecture page has the part on the layers, with the command as it is used, and says which programs that needs.
func TestTheArchitecturePageNamesTheLayers(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	part := func(name string) string {
		_, after, _ := strings.Cut(string(b), "\n## "+name+"\n")
		text, _, _ := strings.Cut(after, "\n## ")
		return text
	}
	for name, wants := range map[string][]string{
		"Layers": {"`layers check [--children] [--parent <owner>/<repository>] [--repo <owner>/<repository>] [<dir>]`", "`layers: <repository>:<file>: <message>`", "`warning:`",
			"`layers: ok (<n> warnings); chain: top > mid > leaf`", "`.pre-commit-hooks.yaml`", "`rev:`", "`SKIP=check-layers`", "`Resolve`", "`Print`", "`GitSource`", "exit code"},
		"Depends on": {"`git`", "`sh`", "`cmd/layers`"},
	} {
		for _, want := range wants {
			if !strings.Contains(part(name), want) {
				t.Errorf("docs/architecture.md, %s, does not mention %q", name, want)
			}
		}
	}
}

// Each key of the hook file is there for a reason that the architecture page gives, and a repository may not change one in
// its own config: with another value the hook could pass and check nothing.
func TestTheHookFile(t *testing.T) {
	b, err := os.ReadFile(".pre-commit-hooks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var hooks []map[string]any
	if err := yaml.Unmarshal(b, &hooks); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{{
		"id": "check-layers", "name": "Check the layers above this repository", "entry": "layers check", "language": "golang",
		"stages": []any{"pre-commit"}, "pass_filenames": false, "always_run": true, "verbose": true, "minimum_pre_commit_version": "3.2.0",
	}}
	if !reflect.DeepEqual(hooks, want) { // no language_version either: pre-commit would download a Go beside that of the machine
		t.Errorf("got %v, want %v", hooks, want)
	}
	// A change of it can turn the check off in every repository that names it, so a run stops for a person there.
	if b, err = os.ReadFile("guardrails.yaml"); err != nil {
		t.Fatal(err)
	}
	var rails struct{ Guarded []struct{ Path string } }
	if err := yaml.Unmarshal(b, &rails); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rails.Guarded, func(g struct{ Path string }) bool { return g.Path == ".pre-commit-hooks.yaml" }) {
		t.Error("guardrails.yaml does not guard .pre-commit-hooks.yaml")
	}
}
