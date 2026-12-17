package schema

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The experiment-retro corpus (testdata/experiment-retro) is shared like the change corpus: ok/ and bad/ hold one
// document each, named experiment-retro.<case>.json, and testdata/reasons.json gives for each bad case, by
// experiment-retro-bad.<case>, the exact error text.
func TestTheExperimentRetroCorpus(t *testing.T) {
	reasons := fixtureReasons(t)
	seen := map[string]bool{}
	for _, verdict := range []string{"ok", "bad"} {
		names, err := filepath.Glob(filepath.Join("testdata", "experiment-retro", verdict, "*.json"))
		if err != nil || len(names) == 0 {
			t.Fatalf("no %s cases: %v", verdict, err)
		}
		for _, name := range names {
			label := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(name), "experiment-retro."), ".json")
			key := "experiment-retro-" + verdict + "." + label
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			t.Run(verdict+"/"+label, func(t *testing.T) {
				_, err := Decode[ExperimentRetro](ContractExperimentRetro, data)
				if verdict == "ok" {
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
		if strings.HasPrefix(key, "experiment-retro-bad.") && !seen[key] {
			t.Errorf("reasons.json gives a reason for %s, which is no case", key)
		}
	}
}

func TestEveryCategoryHasAValidCase(t *testing.T) {
	for _, c := range []string{RetroNoise, RetroPower, RetroGate, RetroConfounds, RetroTaskCoverage, RetroWeights, RetroJudgeBias, RetroTooling} {
		if _, err := os.Stat(filepath.Join("testdata", "experiment-retro", "ok", "experiment-retro."+c+".json")); err != nil {
			t.Errorf("no valid case for the category %s: %v", c, err)
		}
	}
}

func TestTheExperimentRetroIsAnAgentOutput(t *testing.T) {
	if !slices.Contains(Contracts(), ContractExperimentRetro) || !slices.Contains(agentOutputs, ContractExperimentRetro) {
		t.Error("Contracts() and agentOutputs must list ygg.experiment-retro/v1")
	}
}
