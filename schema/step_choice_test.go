package schema

import (
	"encoding/json"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// A ledger from before endpoints says local in gen_ai.provider.name, and the metrics still read it there.
func TestAnOlderLineKeepsItsProvider(t *testing.T) {
	line := `{"schema":"ygg.ledger/v1","seq":7,"time":"2026-11-20T09:00:00Z","ygg.run.id":"20261120-090000-a1b2c3","ygg.node.id":"plan",` +
		`"event":"node_finished","gen_ai.agent.name":"planner","gen_ai.provider.name":"local","gen_ai.request.model":"local/qwen3",` +
		`"ygg.agent.adapter":"pi","gen_ai.usage.input_tokens":10,"prev":"` + zeros + `"}`
	if err := ValidateEvent([]byte(line)); err != nil {
		t.Fatal(err)
	}
	var e gungnir.Event
	if err := json.Unmarshal([]byte(line), &e); err != nil {
		t.Fatal(err)
	}
	if e.Provider != "local" || e.Model != "local/qwen3" {
		t.Errorf("read as %+v", e)
	}
	if again, err := json.Marshal(e); err != nil || string(again) != line {
		t.Errorf("written as %s, %v; want %s", again, err, line)
	}
}
