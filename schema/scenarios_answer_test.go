package schema

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// The answer check's cases are in the scenarios corpus too, under answer/, for Odin's check of the scenarios step's
// answer (CS-T16) and Gleipnir's port of it (CS-T09). Its layout:
//
//   - answer/contract.yaml: the binding contract, an OpenAPI document; the operations are its operationIds
//     (APIContract.Operations), in the document's order. A fixture that holds a contract.yaml of its own is read with
//     that one instead: unknown-operation-of-many has more operations than a problem lists (maxListedOperations).
//   - answer/ok/<label>/ and answer/bad/<label>/: one fixture each, its feature files, read as the corpus's other
//     fixtures, with the patterns of steps.txt and the contract's operations.
//   - answer/reasons.json: for each bad fixture, by its label, the problem its error holds.
const answerCorpus = scenariosCorpus + "/answer"

// answerOperations reads the operation ids of the contract a fixture is read with: its own contract.yaml, or the answer
// corpus's.
func answerOperations(t *testing.T, fixture string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixture, "contract.yaml"))
	if errors.Is(err, os.ErrNotExist) {
		data, err = os.ReadFile(filepath.Join(answerCorpus, "contract.yaml"))
	}
	if err != nil {
		t.Fatal(err)
	}
	ops, err := APIContract{OpenAPI: string(data)}.Operations()
	if err != nil {
		t.Fatalf("contract.yaml: %v", err)
	}
	var ids []string
	for _, o := range ops {
		ids = append(ids, o.ID)
	}
	return ids
}

func TestTheScenariosAnswerCheckReadsItsCorpus(t *testing.T) {
	patterns, ops := corpusPatterns(t), answerOperations(t, answerCorpus)
	if want := []string{"getHealth", "getVersion"}; !slices.Equal(ops, want) {
		t.Fatalf("the contract's operations = %v, want %v", ops, want)
	}
	data, err := os.ReadFile(filepath.Join(answerCorpus, "reasons.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reasons map[string]string
	if err := json.Unmarshal(data, &reasons); err != nil {
		t.Fatalf("reasons.json: %v", err)
	}
	oks, _ := filepath.Glob(filepath.Join(answerCorpus, "ok", "*"))
	bads, _ := filepath.Glob(filepath.Join(answerCorpus, "bad", "*"))
	if many := answerOperations(t, filepath.Join(answerCorpus, "bad", "unknown-operation-of-many")); len(many) <= maxListedOperations {
		t.Fatalf("unknown-operation-of-many's contract has %d operations; it needs more than %d", len(many), maxListedOperations)
	}
	if len(oks) == 0 || len(bads) < 2 {
		t.Fatalf("the answer corpus has %d valid and %d invalid fixtures; it needs one and two", len(oks), len(bads))
	}
	for _, dir := range oks {
		t.Run("ok/"+filepath.Base(dir), func(t *testing.T) {
			if err := corpusFixture(t, dir).CheckAnswer(patterns, answerOperations(t, dir)); err != nil {
				t.Errorf("a valid answer is refused: %v", err)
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
			err := corpusFixture(t, dir).CheckAnswer(patterns, answerOperations(t, dir))
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Contract != ContractScenarios {
				t.Fatalf("CheckAnswer() = %v; want a *ValidationError of %s", err, ContractScenarios)
			}
			if !slices.Equal(ve.Errors, []string{reason}) {
				t.Errorf("the problems are %q, want only %q", ve.Errors, reason)
			}
			// The output's own check, with no patterns and no contract, reads what the answer check refuses.
			if err := corpusFixture(t, dir).Check(); err != nil {
				t.Errorf("Check() = %v; only the answer check knows the patterns and the contract", err)
			}
		})
	}
	for label := range reasons {
		if _, err := os.Stat(filepath.Join(answerCorpus, "bad", label)); err != nil {
			t.Errorf("reasons.json gives a reason for %s, which is no fixture", label)
		}
	}
}

// The answer check needs both the step patterns and the contract's operations: without either it would let through
// what it is for, so it fails as the caller's mistake, with no *ValidationError. A blocked answer is not read.
func TestTheScenariosAnswerCheckNeedsThePatternsAndTheOperations(t *testing.T) {
	s := corpusFixture(t, filepath.Join(answerCorpus, "ok", "version"))
	patterns, ops := corpusPatterns(t), answerOperations(t, answerCorpus)
	for name, err := range map[string]error{
		"no patterns":         s.CheckAnswer(nil, ops),
		"no operations":       s.CheckAnswer(patterns, nil),
		"an empty patterns":   s.CheckAnswer([]StepPattern{}, ops),
		"an empty operations": s.CheckAnswer(patterns, []string{}),
	} {
		var ve *ValidationError
		if !errors.Is(err, ErrAnswerCheckInputs) || errors.As(err, &ve) {
			t.Errorf("%s: CheckAnswer() = %v, want ErrAnswerCheckInputs", name, err)
		}
	}
	blocked := Scenarios{Blocked: &gungnir.Blocked{Reason: "The UI design names no screen for the version."}}
	if err := blocked.CheckAnswer(patterns, ops); err != nil {
		t.Errorf("CheckAnswer() of a blocked answer = %v", err)
	}
}

// ReadAgainst is the reference of a reader given either list alone, as Gleipnir's port reads when the step's workspace
// lacks one of the two files: with no operations (nil or empty) a call is not checked, and with no patterns a step is
// not matched. CheckAnswer is ReadAgainst with both, and Read is ReadAgainst with no operations.
func TestTheScenariosReadAgainstEitherList(t *testing.T) {
	patterns, ops := corpusPatterns(t), answerOperations(t, answerCorpus)
	step := corpusFixture(t, filepath.Join(answerCorpus, "bad", "unknown-step"))
	call := corpusFixture(t, filepath.Join(answerCorpus, "bad", "unknown-operation"))
	const stepReason = `/files/0/text: line 5: the step "the version is shown" matches no step pattern`
	const callReason = "/files/0/text: line 4: the step calls the operation getVersions, which is not in the binding contract: call one of getHealth, getVersion"
	cases := []struct {
		name     string
		s        Scenarios
		steps    []StepPattern
		ops      []string
		problems []string
	}{
		{"the contract alone, a step no pattern matches", step, nil, ops, nil},
		{"the contract alone, an unknown operation", call, nil, ops, []string{callReason}},
		{"an empty pattern list, an unknown operation", call, []StepPattern{}, ops, []string{callReason}},
		{"the patterns alone, an unknown operation", call, patterns, nil, nil},
		{"the patterns alone, a step no pattern matches", step, patterns, nil, []string{stepReason}},
		{"an empty operation list, a step no pattern matches", step, patterns, []string{}, []string{stepReason}},
		{"neither", step, nil, nil, nil},
	}
	for _, c := range cases {
		got, err := c.s.ReadAgainst(c.steps, c.ops)
		var ve *ValidationError
		switch {
		case c.problems == nil && (err != nil || len(got) != 1):
			t.Errorf("%s: ReadAgainst() = %v, %v; want the scenario read", c.name, got, err)
		case c.problems != nil && (!errors.As(err, &ve) || !slices.Equal(ve.Errors, c.problems)):
			t.Errorf("%s: ReadAgainst() = %v; want the problems %q", c.name, err, c.problems)
		}
	}
	both, err := call.ReadAgainst(patterns, ops)
	if answer := call.CheckAnswer(patterns, ops); both != nil || err == nil || answer == nil || err.Error() != answer.Error() {
		t.Errorf("ReadAgainst(both) = %v, %v; CheckAnswer() = %v; want one refusal", both, err, answer)
	}
}
