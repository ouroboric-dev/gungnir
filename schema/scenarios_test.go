package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// The scenarios corpus (testdata/scenarios) is shared: Gleipnir's port of the reader (CS-T09) and the web realm's
// runner, which reads Gherkin with @cucumber/gherkin and the step patterns with @cucumber/cucumber-expressions (CS-T14),
// read the same files. Its layout:
//
//   - steps.txt: the step patterns, one Cucumber Expression per line; blank lines and lines that start with # are
//     skipped (ParseStepPatterns).
//   - ok/<label>/ and bad/<label>/: one fixture each, its feature files. The document is {"files": [{"name", "text"}]}
//     with the files in the order of their names, read with the patterns of steps.txt.
//   - ok/<label>/want.json: what Read returns, {"scenarios": [...]}; each scenario's tags, steps and doc strings are
//     the pickles @cucumber/gherkin compiles.
//   - reasons.json: for each bad fixture, by its label, the problem its error holds.
//   - expressions.json: step patterns and step texts, {"matches": [{"pattern", "text", "args"}]}, where args is
//     null when the text does not match, else the arguments in order (a {string} as a JSON string, an {int} as a
//     JSON number); and {"refused": [{"pattern", "reason"}]}, the patterns outside the subset.
const scenariosCorpus = "testdata/scenarios"

// corpusPatterns reads the corpus's step patterns.
func corpusPatterns(t *testing.T) []StepPattern {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(scenariosCorpus, "steps.txt"))
	if err != nil {
		t.Fatal(err)
	}
	ps, err := ParseStepPatterns(string(data))
	if err != nil {
		t.Fatalf("steps.txt: %v", err)
	}
	return ps
}

// corpusFixture reads the feature files of one fixture as the scenarios' document, in the order of their names.
func corpusFixture(t *testing.T, dir string) Scenarios {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.feature"))
	if err != nil || len(names) == 0 {
		t.Fatalf("%s holds no feature file: %v", dir, err)
	}
	slices.Sort(names)
	var s Scenarios
	for _, n := range names {
		data, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		s.Files = append(s.Files, FeatureFile{Name: filepath.Base(n), Text: string(data)})
	}
	return s
}

func TestTheScenariosReadTheirCorpus(t *testing.T) {
	patterns := corpusPatterns(t)
	data, err := os.ReadFile(filepath.Join(scenariosCorpus, "reasons.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reasons map[string]string
	if err := json.Unmarshal(data, &reasons); err != nil {
		t.Fatalf("reasons.json: %v", err)
	}
	oks, _ := filepath.Glob(filepath.Join(scenariosCorpus, "ok", "*"))
	bads, _ := filepath.Glob(filepath.Join(scenariosCorpus, "bad", "*"))
	if len(oks) == 0 || len(bads) == 0 {
		t.Fatalf("the corpus has %d valid and %d invalid fixtures; it needs both", len(oks), len(bads))
	}
	for _, dir := range oks {
		t.Run("ok/"+filepath.Base(dir), func(t *testing.T) {
			got, err := corpusFixture(t, dir).Read(patterns)
			if err != nil {
				t.Fatalf("a valid fixture is refused: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "want.json"))
			if err != nil {
				t.Fatal(err)
			}
			var want struct{ Scenarios []Scenario }
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&want); err != nil {
				t.Fatalf("want.json: %v", err)
			}
			if !reflect.DeepEqual(got, want.Scenarios) {
				g, _ := json.MarshalIndent(got, "", "  ")
				t.Errorf("Read() =\n%s\nwant (want.json) the pickles of @cucumber/gherkin", g)
			}
		})
	}
	for _, dir := range bads {
		label := filepath.Base(dir)
		t.Run("bad/"+label, func(t *testing.T) {
			reason := reasons[label]
			if reason == "" {
				t.Fatalf("reasons.json gives no reason for the fixture")
			}
			_, err := corpusFixture(t, dir).Read(patterns)
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Contract != ContractScenarios {
				t.Fatalf("Read() = %v; want a *ValidationError of %s", err, ContractScenarios)
			}
			if !slices.Contains(ve.Errors, reason) {
				t.Errorf("the problems %q do not hold the reason %q", ve.Errors, reason)
			}
		})
	}
	for label := range reasons {
		if _, err := os.Stat(filepath.Join(scenariosCorpus, "bad", label)); err != nil {
			t.Errorf("reasons.json gives a reason for %s, which is no fixture", label)
		}
	}
}

func TestTheStepPatternsMatchTheirCorpus(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(scenariosCorpus, "expressions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Matches []struct {
			Pattern, Text string
			Args          []any
		}
		Refused []struct{ Pattern, Reason string }
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&c); err != nil {
		t.Fatal(err)
	}
	for _, m := range c.Matches {
		p, err := NewStepPattern(m.Pattern)
		if err != nil {
			t.Errorf("NewStepPattern(%q) = %v", m.Pattern, err)
			continue
		}
		args, ok := p.Match(m.Text)
		var want []string
		for _, a := range m.Args {
			switch v := a.(type) {
			case string:
				want = append(want, v)
			case json.Number:
				want = append(want, v.String())
			}
		}
		if ok != (m.Args != nil) || ok && !slices.Equal(args, want) {
			t.Errorf("%q matched to %q = %q, %v; want %q, %v", m.Pattern, m.Text, args, ok, want, m.Args != nil)
		}
	}
	for _, r := range c.Refused {
		if _, err := NewStepPattern(r.Pattern); err == nil || err.Error() != r.Reason {
			t.Errorf("NewStepPattern(%q) = %v; want %q", r.Pattern, err, r.Reason)
		}
	}
}

func TestTheStepPatternsFileSkipsCommentsAndNamesTheLineItRefuses(t *testing.T) {
	ps, err := ParseStepPatterns("# a comment\n\n  I open the home page  \nI choose {string}\n")
	if err != nil || len(ps) != 2 || ps[0].String() != "I open the home page" {
		t.Fatalf("ParseStepPatterns() = %v, %v; want the two patterns, trimmed", ps, err)
	}
	const want = "line 2: the step pattern I choose (the) {string}: ( ) optional text is outside the step pattern subset"
	if _, err := ParseStepPatterns("I open the home page\nI choose (the) {string}\n"); err == nil || err.Error() != want {
		t.Errorf("ParseStepPatterns() = %v; want the refusal at line 2", err)
	}
	if ps, err := ParseStepPatterns("# nothing\n"); err == nil {
		t.Errorf("ParseStepPatterns() = %v; want a file with no pattern refused", ps)
	}
}

// Check, which Decode runs for a step's check and submit, reads the scenarios with no list of step patterns: a step
// is then not matched, and every other rule holds.
func TestTheScenariosCheckWithNoStepPatterns(t *testing.T) {
	if err := corpusFixture(t, filepath.Join(scenariosCorpus, "bad", "unknown-step")).Check(); err != nil {
		t.Errorf("Check() = %v; with no step patterns, a step is not matched", err)
	}
	if err := corpusFixture(t, filepath.Join(scenariosCorpus, "bad", "no-level-tag")).Check(); err == nil {
		t.Errorf("Check() accepts a scenario with no level tag")
	}
	if err := (Scenarios{Blocked: &gungnir.Blocked{Reason: "The spec names no screen."}}).Check(); err != nil {
		t.Errorf("Check() of a blocked answer = %v", err)
	}
}

func TestTheScenariosReadTheirFixtures(t *testing.T) {
	runFixtures(t, map[string]fixtureKind{"scenarios": {ContractScenarios, roundTrip[Scenarios]}})
}

func TestTheScenariosAreAnAgentOutput(t *testing.T) {
	if !slices.Contains(Contracts(), ContractScenarios) || !slices.Contains(agentOutputs, ContractScenarios) {
		t.Fatalf("Contracts() and agentOutputs must list %s", ContractScenarios)
	}
	if name, ok := ContractScenarios.SchemaFile(); !ok || name != "scenarios.schema.json" {
		t.Errorf("ContractScenarios.SchemaFile() = %q, %v; want scenarios.schema.json", name, ok)
	}
}

// A file's problems are listed with those of the other files, and a step that matches no pattern is listed at each
// line where it is.
func TestTheScenariosListEveryProblem(t *testing.T) {
	s := Scenarios{Files: []FeatureFile{
		{Name: "a.feature", Text: "Feature: A\n  @api\n  Scenario: One\n    When I open the home page\n"},
		{Name: "b.feature", Text: "Feature: B\n  @api @S01\n  Scenario: One\n    When I wave\n    Then I wave\n"},
	}}
	_, err := s.Read(corpusPatterns(t))
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("Read() = %v", err)
	}
	want := []string{
		"/files/0/text: line 3: the scenario has no id tag, such as @S01",
		`/files/1/text: line 4: the step "I wave" matches no step pattern`,
		`/files/1/text: line 5: the step "I wave" matches no step pattern`,
	}
	if !slices.Equal(ve.Errors, want) {
		t.Errorf("problems = %q; want %q", ve.Errors, want)
	}
}

func TestTheScenariosCountBytesAndNames(t *testing.T) {
	long := "Feature: A\n# " + strings.Repeat("é", MaxFeatureFileBytes/2) + "\n"
	_, err := Scenarios{Files: []FeatureFile{{Name: "a.feature", Text: long}}}.Read(nil)
	if err == nil || !strings.Contains(err.Error(), "/files/0/text: the text is") {
		t.Errorf("Read() of a text over MaxFeatureFileBytes = %v", err)
	}
	ok := "Feature: A\n  @api @S01\n  Scenario: One\n    When I open the home page\n"
	_, err = Scenarios{Files: []FeatureFile{{Name: "a.feature", Text: ok}, {Name: "a.feature", Text: strings.Replace(ok, "S01", "S02", 1)}}}.Read(nil)
	if err == nil || !strings.Contains(err.Error(), "/files/1/name: the file name a.feature is used twice") {
		t.Errorf("Read() of two files of one name = %v", err)
	}
}
