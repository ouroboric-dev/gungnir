package schema

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The change corpus (testdata/changes) is shared: Gleipnir's session tool reads the same files and must refuse each
// bad one with the same reason. Its layout:
//
//   - ok/<kind>.<case>.json and bad/<kind>.<case>.json: one document each, <kind> being proposal or delta.
//   - testdata/reasons.json: for each bad case, by <kind>-bad.<case>, the exact error text.
func decodeChange(kind string, data []byte) error {
	switch kind {
	case "proposal":
		_, err := Decode[Proposal](ContractProposal, data)
		return err
	case "delta":
		_, err := Decode[Delta](ContractDelta, data)
		return err
	}
	return os.ErrInvalid
}

func TestTheChangeContractsCorpus(t *testing.T) {
	reasons := fixtureReasons(t)
	seen := map[string]bool{}
	for _, verdict := range []string{"ok", "bad"} {
		names, err := filepath.Glob(filepath.Join("testdata", "changes", verdict, "*.json"))
		if err != nil || len(names) == 0 {
			t.Fatalf("no %s cases: %v", verdict, err)
		}
		for _, name := range names {
			base := strings.TrimSuffix(filepath.Base(name), ".json")
			kind, label, _ := strings.Cut(base, ".")
			key := kind + "-" + verdict + "." + label
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			t.Run(verdict+"/"+base, func(t *testing.T) {
				err := decodeChange(kind, data)
				if verdict == "ok" {
					if _, has := reasons[key]; has {
						t.Errorf("reasons.json gives a reason for a valid case")
					}
					if err != nil {
						t.Fatalf("a valid case is refused: %v", err)
					}
					return
				}
				seen[key] = true
				reason := reasons[key]
				if reason == "" {
					t.Fatalf("reasons.json gives no reason for %s", key)
				}
				if err == nil {
					t.Fatal("an invalid case is read")
				}
				if !strings.Contains(err.Error(), reason) {
					t.Errorf("the error does not hold the reason %q: %v", reason, err)
				}
			})
		}
	}
	for key := range reasons {
		if (strings.HasPrefix(key, "proposal-bad.") || strings.HasPrefix(key, "delta-bad.")) && !seen[key] {
			t.Errorf("reasons.json gives a reason for %s, which is no case", key)
		}
	}
}

func TestTheChangeContractsAreAgentOutputs(t *testing.T) {
	for _, c := range []Contract{ContractProposal, ContractDelta} {
		if !slices.Contains(Contracts(), c) || !slices.Contains(agentOutputs, c) {
			t.Errorf("Contracts() and agentOutputs must list %s", c)
		}
	}
}
