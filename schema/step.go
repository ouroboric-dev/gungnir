package schema

import (
	"fmt"
	"path/filepath"
)

// Step is a step.yaml (spec §3.2): an agent node without its place in a graph. Its fields are an agent node's.
// Whether a step may serve as a loop's reviewer (output ygg.review/v1, and no scratch, read_only or when) is
// known only at its use, so ParseStep leaves that rule to the resolver.
type Step struct {
	Name      string           `yaml:"name"`
	Version   string           `yaml:"version"`
	Role      string           `yaml:"role"`
	Prompt    string           `yaml:"prompt"` // a local path inside the part's folder; the resolver reads it
	Scratch   bool             `yaml:"scratch"`
	ReadOnly  bool             `yaml:"read_only"`
	When      string           `yaml:"when"`
	Input     []string         `yaml:"input"`
	Output    string           `yaml:"output"`
	Skills    []string         `yaml:"skills"`
	MaxTurns  int              `yaml:"max_turns"`
	MaxTokens int              `yaml:"max_tokens"`
	Timeout   Duration         `yaml:"timeout"`
	Params    map[string]Param `yaml:"params"`
}

// stepFits is what a step's parameters may set, and the kinds that fit (spec §3.5).
var stepFits = map[string][]ParamKind{
	"max_turns":  {ParamCount},
	"max_tokens": {ParamTokens},
	"timeout":    {ParamDuration},
	"role":       {ParamRole},
}

// ParseStep parses step.yaml strictly against step.schema.json, then checks what the schema can't say.
func ParseStep(file string, data []byte) (*Step, error) {
	var s Step
	if err := parseYAML(file, "step.schema.json", data, &s); err != nil {
		return nil, err
	}
	keys, err := writtenKeys(file, data)
	if err != nil {
		return nil, err
	}
	if !filepath.IsLocal(s.Prompt) {
		return nil, fmt.Errorf("%s: step %s: prompt %q must be a path inside the step's folder", file, s.Name, s.Prompt)
	}
	if !isContract(s.Output) {
		return nil, fmt.Errorf("%s: step %s: output %q is not a contract", file, s.Name, s.Output)
	}
	if err := checkParams("step "+s.Name, s.Params, stepFits, func(f string) bool { return keys[f] }); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if !keys["role"] && !setsField(s.Params, "role") {
		return nil, fmt.Errorf("%s: step %s: role is missing", file, s.Name)
	}
	return &s, nil
}

func setsField(params map[string]Param, field string) bool {
	for _, p := range params {
		if p.Sets == field {
			return true
		}
	}
	return false
}

func isContract(id string) bool {
	for _, c := range Contracts() {
		if string(c) == id {
			return true
		}
	}
	return false
}

// writtenKeys returns the top-level keys a manifest writes.
func writtenKeys(file string, data []byte) (map[string]bool, error) {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return nil, err
	}
	m, _ := doc.(map[string]any)
	keys := make(map[string]bool, len(m))
	for k, v := range m {
		keys[k] = true
		if sub, ok := v.(map[string]any); ok && k == "switches" {
			for n := range sub {
				keys["switches."+n] = true
			}
		}
	}
	return keys, nil
}
