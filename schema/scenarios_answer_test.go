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
//     (APIContract.Operations).
//   - answer/ok/<label>/ and answer/bad/<label>/: one fixture each, its feature files, read as the corpus's other
//     fixtures, with the patterns of steps.txt and the contract's operations.
//   - answer/reasons.json: for each bad fixture, by its label, the problem its error holds.
const answerCorpus = scenariosCorpus + "/answer"

// answerOperations reads the operation ids of the answer corpus's contract.
func answerOperations(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(answerCorpus, "contract.yaml"))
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
	patterns, ops := corpusPatterns(t), answerOperations(t)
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
	if len(oks) == 0 || len(bads) < 2 {
		t.Fatalf("the answer corpus has %d valid and %d invalid fixtures; it needs one and two", len(oks), len(bads))
	}
	for _, dir := range oks {
		t.Run("ok/"+filepath.Base(dir), func(t *testing.T) {
			if err := corpusFixture(t, dir).CheckAnswer(patterns, ops); err != nil {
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
			err := corpusFixture(t, dir).CheckAnswer(patterns, ops)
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
	patterns, ops := corpusPatterns(t), answerOperations(t)
	for name, err := range map[string]error{
		"no patterns":   s.CheckAnswer(nil, ops),
		"no operations": s.CheckAnswer(patterns, nil),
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
