package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// serverAddresses are values that no field of a ledger, a view or a record takes: each names a server.
var serverAddresses = []string{
	"LOCALHOST:8080", "LocalHost:8080/v1", "me@LocalHost:8080", "me@10.0.0.5:8080", "me@gpu.lan:8080/v1", "me@[::1]:8080",
	"me:pw@10.0.0.5:8080", "me:p/w@x@h.example:80", "me:pw@h.example:8", "me:pw@h.example/v1", "me:pw@h.example", "me:pw@localhost", ":pw@10.0.0.5", "me:pw@gpubox:8080",
	"me@corp.example:pw@h.example", "me@corp.example:pw@10.0.0.5", "me@corp.example:pw@gpubox:8080", "//me:pw@h.example",
	"https://models.example/v1", "http://10.0.0.5:8080", "http://gpubox/v1", "https://me:pw@models.example", "unix:///run/x.sock",
	"localhost:8080", "localhost:8080/v1", "10.0.0.5:80", "10.0.0.5:8080/v1", "[fd00::5]:8080", "[::1]:8080/v1",
	"models.example:8080", "models.example:8080/v1", "gpu-1.lan:10", "Models.Example:443", "models.example.:8080",
}

// ownNames are names that servers give to models. None is an address.
var ownNames = []string{
	"amazon.nova-pro-v1:0", "anthropic.claude-3-5-sonnet-20241022-v2:0", "us.anthropic.claude-opus-5-v1:0", "anthropic.claude-v2:1",
	"meta.llama3-70b-instruct-v1:0", "mistral.mistral-large-2407-v1:0",
	"model@q4_k_m", "qwen3-8b@8bit", "claude-3-5-sonnet@20240620", "qwen3:8b@q4_k_m", "qwen2.5:7b@v1.5",
	"qwen3:8b@sha256:0123456789012345678901234567890123456789012345678901234567890123",
	// Ollama: a name, a tag, and the host of another library
	"mistral:2409", "qwen3:8", "qwen3:8080", "llama3:8b", "phi:3", "qwen2.5:7", "qwen2.5:32b-instruct-q4_K_M", "llama3.1:latest", "library/llama3.1:70",
	"hf.co/unsloth/Qwen3-GGUF:Q4_K_M", "registry.example/team/m:8b", "localhost/m",
	// LM Studio: a quant after an @
	"qwen/qwen3-coder-30b", "qwen2.5-7b-instruct@q4_k_m", "qwen3-8b@8bit", "text-embedding-nomic-embed-text-v1.5",
	// vLLM: the name on Hugging Face, or a folder
	"Qwen/Qwen3-32B-AWQ", "meta-llama/Llama-3.3-70B-Instruct", "/models/Qwen3-32B",
	// llama.cpp: a file, or a repository with its quant
	"model.gguf", "Qwen3-30B-A3B-UD-Q4_K_XL.gguf", "/models/qwen3.gguf", "../models/model.gguf", "ggml-org/gemma-3-4b-it-GGUF:Q4_K_M",
	// OpenRouter and Claude
	"anthropic/claude-opus-5", "qwen/qwen3:free", "z-ai/glm-5:thinking", "openai/gpt-4.1:2409", "~vendor/model", "claude-opus-5[1m]", "model@2026-10-01",
}

// placed is a line of a session that names its place.
func placed(model, endpoint, own string, paid *bool) gungnir.Event {
	e := event(gungnir.EventNodeFinished)
	e.Node, e.Role, e.Model, e.Endpoint, e.EndpointModel, e.Paid = "plan", "planner", model, endpoint, own, paid
	return e
}

func validateEvent(t *testing.T, e gungnir.Event) error {
	t.Helper()
	line, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return ValidateEvent(line)
}

func TestAnEventNamesItsEndpoint(t *testing.T) {
	yes, no := true, false
	line, err := json.Marshal(placed("qwen3", "my-server", "vendor/qwen3:free", &no))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"gen_ai.request.model":"qwen3"`, `"ygg.endpoint.name":"my-server"`, `"ygg.endpoint.model":"vendor/qwen3:free"`, `"ygg.endpoint.paid":false`} {
		if !strings.Contains(string(line), want) {
			t.Errorf("the line lacks %s:\n%s", want, line)
		}
	}
	if err := ValidateEvent(line); err != nil {
		t.Errorf("an unpaid session: %v", err)
	}
	for _, own := range ownNames {
		if err := validateEvent(t, placed("qwen3", "openrouter", own, &yes)); err != nil {
			t.Errorf("the endpoint's name %q for the model: %v", own, err)
		}
	}
	for _, a := range serverAddresses {
		if validateEvent(t, placed("qwen3", "my-server", a, &yes)) == nil {
			t.Errorf("the address %q passed as the endpoint's name for the model", a)
		}
		if validateEvent(t, placed(a, "my-server", "qwen3", &yes)) == nil {
			t.Errorf("the address %q passed as the model", a)
		}
		if validateEvent(t, placed("qwen3", a, "qwen3", &yes)) == nil {
			t.Errorf("the address %q passed as the endpoint", a)
		}
	}
	for name, e := range map[string]gungnir.Event{
		"no endpoint":         placed("qwen3", "", "qwen3", &yes),
		"no name of its own":  placed("qwen3", "my-server", "", &yes),
		"nothing about money": placed("qwen3", "my-server", "qwen3", nil),
	} {
		if validateEvent(t, e) == nil {
			t.Errorf("a line with half a place passed: %s", name)
		}
	}
}

func TestAnOlderLineReadsAsBefore(t *testing.T) {
	for _, model := range []string{"opus", "openrouter/vendor/model", "local/qwen3", "http://10.0.0.5:8080"} {
		e := event(gungnir.EventNodeFinished)
		e.Node, e.Role, e.Provider, e.Model = "plan", "planner", "local", model
		if err := validateEvent(t, e); err != nil {
			t.Errorf("the model %q on a line with no endpoint: %v", model, err)
		}
	}
}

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
	if e.Provider != "local" || e.Model != "local/qwen3" || e.Endpoint != "" || e.Paid != nil {
		t.Errorf("read as %+v", e)
	}
	if again, err := json.Marshal(e); err != nil || string(again) != line {
		t.Errorf("written as %s, %v; want %s", again, err, line)
	}
}

// withSteps is a good document of the contract with steps at its place: in the document itself, or in its first pack.
func withSteps(t *testing.T, c Contract, steps any) []byte {
	t.Helper()
	raw := map[Contract][]byte{
		ContractRunView: []byte(settledRunView),
		ContractRecord:  readFixture(t, "run-record-ok-metrics.json"),
		ContractGraphStore: []byte(`{"graphs_dir": "/graphs", "packs": [{"name": "software", "version": "1.0.0", "dir": "/graphs/software"}],
			"roles": [{"name": "planner", "agent": "claude-code", "model": "opus"}], "realms": [], "about": ` + storeWords + `}`),
	}[c]
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	at := doc
	if c == ContractGraphStore {
		at = doc["packs"].([]any)[0].(map[string]any)
	}
	if steps != nil {
		at["steps"] = steps
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var stepContracts = []Contract{ContractRunView, ContractRecord, ContractGraphStore}

func TestStepsMayNameTheirChoice(t *testing.T) {
	yes, no := true, false
	steps := map[string]StepChoice{
		"plan":              {Agent: "claude-code", Model: "opus", Effort: "high", Endpoint: "claude", EndpointModel: "opus", Paid: &no},
		"implement-quality": {Agent: "pi", Model: "qwen3", Effort: "off", Endpoint: "openrouter", EndpointModel: "vendor/qwen3:free", Paid: &yes},
		"script":            {Agent: "scripted", Model: "none"}, // a scripted step has no place
	}
	for _, c := range stepContracts {
		if err := Validate(c, withSteps(t, c, nil)); err != nil {
			t.Errorf("%s without steps: %v", c, err)
		}
		if err := Validate(c, withSteps(t, c, steps)); err != nil {
			t.Errorf("%s: %v", c, err)
		}
	}
	view, err := Decode[RunView](ContractRunView, withSteps(t, ContractRunView, steps))
	if err != nil || !reflect.DeepEqual(view.Steps, steps) {
		t.Errorf("the run view's steps are %+v, %v", view.Steps, err)
	}
	store, err := Decode[GraphStore](ContractGraphStore, withSteps(t, ContractGraphStore, steps))
	if err != nil || !reflect.DeepEqual(store.Packs[0].Steps, steps) {
		t.Errorf("the store's steps are %+v, %v", store.Packs, err)
	}
	for name, doc := range map[string]any{"run view": RunView{}, "pack": GraphStorePack{}} {
		if raw, err := json.Marshal(doc); err != nil || strings.Contains(string(raw), `"steps"`) {
			t.Errorf("a %s with no steps writes them: %s, %v", name, raw, err)
		}
	}
}

func TestABadStepIsRefused(t *testing.T) {
	good := func() map[string]any {
		return map[string]any{"agent": "pi", "model": "qwen3", "effort": "low", "endpoint": "my-server", "endpoint_model": "vendor/qwen3", "paid": true}
	}
	for _, c := range stepContracts {
		check := func(what, step string, change func(map[string]any)) {
			t.Helper()
			s := good()
			change(s)
			if Validate(c, withSteps(t, c, map[string]any{step: s})) == nil {
				t.Errorf("%s: %s passed", c, what)
			}
		}
		if err := Validate(c, withSteps(t, c, map[string]any{"plan": good()})); err != nil {
			t.Fatalf("%s: the good step: %v", c, err)
		}
		for _, a := range serverAddresses {
			for _, key := range []string{"agent", "model", "effort", "endpoint", "endpoint_model"} {
				check("the address "+a+" as "+key, "plan", func(s map[string]any) { s[key] = a })
			}
		}
		check("an address as a step", "gpubox:8080", func(map[string]any) {})
		check("an effort of a server's own", "plan", func(s map[string]any) { s["effort"] = "max" })
		check("an unknown key", "plan", func(s map[string]any) { s["url"] = "x" })
		for _, key := range []string{"agent", "model", "endpoint", "endpoint_model", "paid"} {
			check("a step without "+key, "plan", func(s map[string]any) { delete(s, key) })
		}
	}
}

// The ledger takes every name that the config takes, so a run that started never fails for one.
func TestAnAddressIsNoNameOfAModel(t *testing.T) {
	parse := func(as string) error {
		entry := EndpointModel{As: as, Context: 1000, Output: 100}
		_, err := entry.complete("qwen3", false, nil)
		return err
	}
	for _, own := range ownNames {
		if err := parse(own); err != nil {
			t.Errorf("as %q: %v", own, err)
		}
	}
	for _, a := range serverAddresses {
		if err := parse(a); err == nil || !strings.HasPrefix(err.Error(), "as: ") || strings.Contains(err.Error(), a) {
			t.Errorf("as %q: %v; want a refusal that names as and does not show the value", a, err)
		}
	}
	defs := readSchemaFile(t, "run-record.schema.json")["$defs"].(map[string]any)
	if defs["endpoint_name"].(map[string]any)["pattern"] != endpointName.String() {
		t.Error("an endpoint's name has another form in the ledger than in the config")
	}
}
