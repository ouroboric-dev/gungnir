package schema

import (
	"fmt"
	"sort"
	"strings"
)

// LoopReviewer is one reviewer of a loop: the id is the second half of its session key, the step a reference.
type LoopReviewer struct {
	ID   string `yaml:"id"`
	Step string `yaml:"step"`
}

// Loop is a loop.yaml (spec §3.3): an implementer run against the check ladder and reviewers. The check ladder is
// never a field; with Implementer "leaf" it is the realm's.
type Loop struct {
	Name        string          `yaml:"name"`
	Version     string          `yaml:"version"`
	Implementer string          `yaml:"implementer"` // "leaf", or a step reference
	Role        string          `yaml:"role"`
	Input       []string        `yaml:"input"`
	Output      string          `yaml:"output"`
	Attempts    int             `yaml:"attempts"`
	MaxTurns    int             `yaml:"max_turns"`
	MaxTokens   int             `yaml:"max_tokens"`
	Timeout     Duration        `yaml:"timeout"`
	Reviewers   []LoopReviewer  `yaml:"reviewers"`
	Switches    map[string]bool `yaml:"switches"`
	Scenarios   bool            `yaml:"scenarios"` // the loop runs the scenarios that are due as its last rung (change binding-contract-and-scenarios)
	// ScenariosTimeout bounds the scenarios rung; only with Scenarios. Unset, the flat node takes DefaultScenariosTimeout.
	ScenariosTimeout Duration         `yaml:"scenarios_timeout"`
	Params           map[string]Param `yaml:"params"`
	Full             string           `yaml:"full"`         // FullLast or FullTask; empty: the checks run in full on every attempt
	ChecksFirst      bool             `yaml:"checks_first"` // the checks run before the implementer's first attempt
}

// The bounds the flat graph puts on a loop node (graph.schema.json); a part that passes them can't be refused later
// naming a flat node.
const (
	loopMinAttempts  = 1
	loopMaxAttempts  = 10
	loopMaxReviewers = 5
)

// LoopImplementerLeaf is the implementer whose prompt and checks the task leaf's realm gives.
const LoopImplementerLeaf = "leaf"

// loopFits is what a loop's parameters may set, and the kinds that fit (spec §3.5). Its implementer: leaf is
// never a parameter: a step parameter holds a reference, and "leaf" is none.
var loopFits = map[string][]ParamKind{
	"attempts":          {ParamCount},
	"max_turns":         {ParamCount},
	"max_tokens":        {ParamTokens},
	"timeout":           {ParamDuration},
	"scenarios_timeout": {ParamDuration},
	"role":              {ParamRole},
	"reviewers":         {ParamSteps},
	"implementer":       {ParamStep},
	"switches.<name>":   {ParamSwitch},
}

// ParseLoop parses loop.yaml strictly against loop.schema.json, then checks what the schema can't say: the
// parameters of spec §3.5, the implementer, the reviewers' ids, and that a scenarios_timeout, written or set by a
// parameter, is on a loop with scenarios: true. The names of switches the engine offers
// are the resolver's to check.
func ParseLoop(file string, data []byte) (*Loop, error) {
	// The schema refuses a stray scenarios_timeout too, with a reason that does not name the key.
	doc, err := decodeYAML(file, data)
	if err != nil {
		return nil, err
	}
	m, _ := doc.(map[string]any)
	if _, has := m["scenarios_timeout"]; has && m["scenarios"] != true {
		who := "a loop with no name"
		if name, ok := m["name"].(string); ok && name != "" {
			who = "loop " + name
		}
		return nil, fmt.Errorf("%s: %s: %s; this one is a loop %s", file, who, scenariosTimeoutOnLoop, withScenarios(m))
	}
	var l Loop
	if err := parseYAML(file, "loop.schema.json", data, &l); err != nil {
		return nil, err
	}
	keys, err := writtenKeys(file, data)
	if err != nil {
		return nil, err
	}
	part := "loop " + l.Name
	fail := func(format string, a ...any) (*Loop, error) {
		return nil, fmt.Errorf("%s: %s: %s", file, part, fmt.Sprintf(format, a...))
	}
	if !isContract(l.Output) {
		return fail("output %q is not a contract", l.Output)
	}
	if err := checkParams(part, l.Params, loopFits, func(f string) bool { return keys[f] }); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if setsField(l.Params, "scenarios_timeout") && !l.Scenarios {
		return fail("a parameter sets scenarios_timeout, which bounds the scenarios rung: the loop needs scenarios: true")
	}
	if !keys["role"] && !setsField(l.Params, "role") {
		return fail("role is missing")
	}
	if keys["implementer"] {
		if l.Implementer != LoopImplementerLeaf {
			if _, err := ParseRef(l.Implementer); err != nil {
				return fail("implementer must be %q or a step reference: %v", LoopImplementerLeaf, err)
			}
		}
	} else if !setsField(l.Params, "implementer") {
		return fail("implementer is missing: write %q or a step reference, or set it by a parameter", LoopImplementerLeaf)
	}
	if keys["reviewers"] {
		seen := map[string]bool{}
		for _, r := range l.Reviewers {
			if _, err := ParseRef(r.Step); err != nil {
				return fail("reviewer %s: %v", r.ID, err)
			}
			if seen[r.ID] {
				return fail("the reviewer id %s is used twice", r.ID)
			}
			seen[r.ID] = true
		}
	} else if !setsField(l.Params, "reviewers") {
		return fail("reviewers is missing: write them, or set them by a parameter")
	}
	for _, n := range sortedParamNames(l.Params) {
		p := l.Params[n]
		if p.Sets == "attempts" && p.Kind == ParamCount {
			if *p.Max > loopMaxAttempts {
				return fail("parameter %s of %s: max %d is above %d, the most attempts a loop may have", n, l.Name, *p.Max, loopMaxAttempts)
			}
			if *p.Min < loopMinAttempts {
				return fail("parameter %s of %s: min %d is below %d, the fewest attempts a loop may have", n, l.Name, *p.Min, loopMinAttempts)
			}
		}
	}
	// A parameter's reviewers take their step's part name as id, so a default list must keep them unique.
	for _, n := range sortedParamNames(l.Params) {
		p := l.Params[n]
		if p.Sets != "reviewers" {
			continue
		}
		v, _ := p.Value(p.Default)
		if _, err := ReviewersFromSteps(v.([]string)); err != nil {
			return fail("parameter %s of %s: its default %v", n, l.Name, err)
		}
	}
	for n := range l.Switches {
		if strings.TrimSpace(n) == "" {
			return fail("a switch has no name")
		}
	}
	return &l, nil
}

func sortedParamNames(m map[string]Param) []string {
	out := make([]string, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ReviewersFromSteps returns the reviewers a steps value gives a loop, in order (spec §3.3): each takes its step's
// part name as id. It refuses more steps than a loop may have reviewers, and two steps of one part name, whose ids
// would collide. A loop's steps parameter's default (ParseLoop) and a value the resolver sets keep this one rule.
func ReviewersFromSteps(steps []string) ([]LoopReviewer, error) {
	if len(steps) > loopMaxReviewers {
		return nil, fmt.Errorf("holds %d steps, above %d, the most reviewers a loop may have", len(steps), loopMaxReviewers)
	}
	out := make([]LoopReviewer, 0, len(steps))
	seen := map[string]bool{}
	for _, s := range steps {
		ref, err := ParseRef(s)
		if err != nil {
			return nil, err
		}
		if seen[ref.Part] {
			return nil, fmt.Errorf("holds the part %s twice, so their ids would collide", ref.Part)
		}
		seen[ref.Part] = true
		out = append(out, LoopReviewer{ID: ref.Part, Step: s})
	}
	return out, nil
}
