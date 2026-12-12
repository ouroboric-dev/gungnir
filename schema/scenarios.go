package schema

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ouroboric-dev/gungnir"
)

// Scenarios is the scenarios step's answer (ygg.scenarios/v1, change binding-contract-and-scenarios): the product's
// scenarios as Gherkin feature files, which Odin publishes to docs/scenarios/. Check holds the rules the JSON Schema
// cannot say, so the step's check and submit refuse scenarios while it drafts. With Blocked set, Files may be empty.
type Scenarios struct {
	Files   []FeatureFile    `json:"files,omitzero"`
	Blocked *gungnir.Blocked `json:"blocked,omitempty"`
	Notes   []string         `json:"notes,omitzero"`
}

// FeatureFile is one feature file: its name in docs/scenarios/ and its Gherkin text.
type FeatureFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Scenario is one scenario as Read returns it: its file, its id (S01, from the tag @S01), its level (LevelAPI or
// LevelBrowser), the operations its "I call" steps name, each once, in the order of their first call, and what
// @cucumber/gherkin compiles it to (its pickle): its name, its tags as written, and its steps, the Background's first.
type Scenario struct {
	File       string         `json:"file"`
	ID         string         `json:"id"`
	Level      string         `json:"level"`
	Operations []string       `json:"operations"`
	Name       string         `json:"name"`
	Tags       []string       `json:"tags"`
	Steps      []ScenarioStep `json:"steps"`
}

// ScenarioStep is one step of a pickle: its text, with no keyword, and its doc string's content, if it has one.
type ScenarioStep struct {
	Text      string  `json:"text"`
	DocString *string `json:"doc_string,omitempty"`
}

// The level tags of a scenario: @api goes to the API alone, @browser through the web app.
const (
	LevelAPI     = "api"
	LevelBrowser = "browser"
)

// MaxFeatureFileBytes is the most bytes of one feature file. The schema's maxLength counts characters.
const MaxFeatureFileBytes = 64 << 10

// Check refuses scenarios that Read refuses with no step patterns: a step's check and submit do not know the realm's
// list. A blocked answer is not read.
func (s Scenarios) Check() error {
	if s.Blocked != nil {
		return nil
	}
	_, err := s.Read(nil)
	return err
}

// Read reads the files, in order, and returns their scenarios, or a *ValidationError that lists the problems at JSON
// pointers under /files, with the line of each. It reads a subset of Gherkin, in which every file it accepts is valid
// Gherkin that @cucumber/gherkin compiles to the same scenarios, tags, steps and doc strings:
//
//   - one Feature: per file, first after comments and blank lines, with free description lines;
//   - at most one Background:, with no tags, before the first Scenario:;
//   - Scenario: with its tags on the lines right above it, and at least one step;
//   - steps with Given, When, Then, And or But and some text;
//   - a doc string fenced with """, on the line right after a step that ends in with:, which every such step has.
//     Its content is what Gherkin makes of it: the indentation of the opening """ is taken from each line (all of a
//     line's indentation, when it has less), and an escaped delimiter \"\"\" is read as """. Gherkin unescapes only
//     the first on a line, so a line that holds two is refused;
//   - comment lines and blank lines; lines end in \n or \r\n, and only spaces and tabs are blank.
//
// Every other construct is refused by name, never skipped: Scenario Outline, Scenario Template, Examples, Scenarios,
// Example, Rule, a data table, a doc string fenced with backticks or with a content type, * as a step keyword, tags on
// the Feature or a Background, # language:, and the Feature's other names, Ability and Business Need. A scenario also
// needs one id tag (@S01) that no other scenario has, and one level tag, @api or @browser. Other tags are kept. With
// steps given, every step's text must match one of them; with none (nil), steps are not matched.
func (s Scenarios) Read(steps []StepPattern) ([]Scenario, error) {
	return s.ReadAgainst(steps, nil)
}

// ReadAgainst is Read given either list, or both, of the scenarios step's checks: the step patterns, which every
// step's text must match, and the binding contract's operation ids, which every "I call <operation>" step must name.
// A list that is nil or empty is not given, and its rule is skipped. Each problem is at the line of its step, the
// Background's included: `the step "<text>" matches no step pattern`, and `the step calls the operation <id>, which
// is not in the binding contract: call one of <ids>`, the ids in the contract's order, at most 30 of them and then
// "and <n> more". It is the reference of Gleipnir's port (CS-T09), which reads with the files the step's workspace
// holds; CheckAnswer is ReadAgainst with both lists.
func (s Scenarios) ReadAgainst(steps []StepPattern, operations []string) ([]Scenario, error) {
	if len(steps) == 0 {
		steps = nil
	}
	if len(operations) == 0 {
		operations = nil
	}
	var out []Scenario
	var problems []string
	names := map[string]bool{}
	ids := map[string]bool{}
	for i, f := range s.Files {
		if names[f.Name] {
			problems = append(problems, fmt.Sprintf("/files/%d/name: the file name %s is used twice: give each file its own name", i, f.Name))
		}
		names[f.Name] = true
		r := gherkinReader{at: fmt.Sprintf("/files/%d/text", i), file: f.Name, steps: steps, operations: operations, ids: ids}
		out = append(out, r.read(f.Text)...)
		problems = append(problems, r.problems...)
	}
	if len(problems) > 0 {
		return nil, &ValidationError{Contract: ContractScenarios, Errors: problems[:min(len(problems), maxErrors)]}
	}
	return out, nil
}

var (
	// gherkinLanguage is @cucumber/gherkin's LANGUAGE_PATTERN, on a line with its indentation taken away.
	gherkinLanguage = regexp.MustCompile(`^#[ \t]*language[ \t]*:[ \t]*[a-zA-Z_-]+[ \t]*$`)
	gherkinTag      = regexp.MustCompile(`^@[A-Za-z0-9_-]+$`)
	scenarioIDTag   = regexp.MustCompile(`^@S[0-9]+$`)
	// callSteps are the factory's generic step "I call <operation>", with a body or without: the operation is the
	// argument.
	callSteps = []StepPattern{mustStepPattern(`I call {string}`), mustStepPattern(`I call {string} with:`)}
)

// gherkinRefused are the keyword lines outside the subset, by the start of a line with its indentation taken away, and
// what to say.
var gherkinRefused = []struct{ prefix, problem string }{
	{"Scenario Outline:", "Scenario Outline is outside the subset: write one Scenario for each case"},
	{"Scenario Template:", "Scenario Template is outside the subset: write one Scenario for each case"},
	{"Examples:", "Examples is outside the subset: write one Scenario for each case"},
	{"Scenarios:", "Scenarios is outside the subset: write one Scenario for each case"},
	{"Example:", "Example is outside the subset: write Scenario:"},
	{"Rule:", "Rule is outside the subset"},
	{"Ability:", "Ability is outside the subset: write Feature:"},
	{"Business Need:", "Business Need is outside the subset: write Feature:"},
	{"|", "a data table is outside the subset: put the step's JSON in a doc string"},
	{"```", "a doc string fenced with ``` is outside the subset: fence it with \"\"\""},
	{"* ", "* as a step keyword is outside the subset: use Given, When, Then, And or But"},
}

// gherkinStepKeywords are the step keywords of the subset, with the space Gherkin requires after them.
var gherkinStepKeywords = []string{"Given ", "When ", "Then ", "And ", "But "}

// errGherkinStop ends the reading of a file at its first problem of structure: what follows cannot be read.
type errGherkinStop struct{}

// gherkinReader reads one feature file and keeps its problems.
type gherkinReader struct {
	at, file   string
	steps      []StepPattern
	operations []string        // the binding contract's operation ids; nil, a call is not checked
	ids        map[string]bool // the ids of the files read before, and of this one
	problems   []string

	lines      []string
	background []ScenarioStep
	scenarios  []Scenario
	openAt     int // the line of the scenario read last, until it is closed
}

func (r *gherkinReader) fail(line int, format string, args ...any) {
	where := r.at + ": "
	if line > 0 {
		where += fmt.Sprintf("line %d: ", line)
	}
	r.problems = append(r.problems, where+fmt.Sprintf(format, args...))
}

// stop records a problem of structure and ends the reading of the file.
func (r *gherkinReader) stop(line int, format string, args ...any) {
	r.fail(line, format, args...)
	panic(errGherkinStop{})
}

func (r *gherkinReader) read(text string) (out []Scenario) {
	if len(text) > MaxFeatureFileBytes {
		r.fail(0, "the text is %d bytes; the most is %d", len(text), MaxFeatureFileBytes)
		return nil
	}
	if !utf8.ValidString(text) {
		r.fail(0, "the text is not UTF-8")
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(errGherkinStop); !ok {
				panic(p)
			}
			out = nil
		}
	}()
	r.lines = strings.Split(text, "\n")
	for i, l := range r.lines {
		l = strings.TrimSuffix(l, "\r")
		r.lines[i] = l
		for _, c := range l {
			if c != '\t' && (unicode.IsControl(c) || c != ' ' && unicode.IsSpace(c) || c == 0xFEFF) {
				r.stop(i+1, "the character U+%04X is outside the subset: use spaces and tabs", c)
			}
		}
	}
	r.walk()
	if len(r.scenarios) == 0 {
		r.fail(0, "the file holds no Scenario")
	}
	return r.scenarios
}

// walk reads the lines in order. state is where the reader is: before the Feature, in its description, in the
// Background, or in a scenario.
func (r *gherkinReader) walk() {
	const (
		start = iota
		description
		background
		scenario
	)
	state := start
	var tags []string
	tagsAt := 0
	withAt := 0 // the line of a step that ends in with:, whose doc string must come next
	for i := 0; i < len(r.lines); i++ {
		n, line := i+1, r.lines[i]
		trimmed := strings.TrimLeft(line, " \t")
		fence := strings.HasPrefix(trimmed, `"""`)
		if gherkinLanguage.MatchString(trimmed) {
			r.stop(n, "# language: is outside the subset: the steps are English")
		}
		for _, k := range gherkinRefused {
			if strings.HasPrefix(trimmed, k.prefix) {
				r.stop(n, "%s", k.problem)
			}
		}
		if withAt > 0 && !fence {
			r.stop(withAt, "the step ends in with: but no doc string follows it on the next line")
		}
		if tagsAt > 0 && !strings.HasPrefix(trimmed, "@") && !strings.HasPrefix(trimmed, "Scenario:") {
			switch {
			case strings.HasPrefix(trimmed, "Feature:"):
				r.stop(n, "tags on the Feature are outside the subset: put the tags on each Scenario")
			case strings.HasPrefix(trimmed, "Background:"):
				r.stop(n, "tags on a Background are outside the subset: put the tags on each Scenario")
			default:
				r.stop(n, "the tags are not right above a Scenario")
			}
		}
		step, isStep := gherkinStep(trimmed)
		switch {
		case fence:
			if withAt == 0 {
				r.stop(n, "a doc string after a step that does not end in with: is outside the subset")
			}
			withAt = 0
			i = r.docString(i)
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
		case strings.HasPrefix(trimmed, "@"):
			for _, t := range strings.FieldsFunc(trimmed, func(c rune) bool { return c == ' ' || c == '\t' }) {
				if !gherkinTag.MatchString(t) {
					r.stop(n, "the tag %s is outside the subset: a tag is @ then letters, digits, _ and -", t)
				}
				tags = append(tags, t)
			}
			if tagsAt == 0 {
				tagsAt = n
			}
		case state == start && !strings.HasPrefix(trimmed, "Feature:"):
			r.stop(n, "the file must start with Feature:, after comments and blank lines")
		case strings.HasPrefix(trimmed, "Feature:"):
			if state != start {
				r.stop(n, "a second Feature: a file holds one")
			}
			state = description
		case strings.HasPrefix(trimmed, "Background:"):
			if state == scenario {
				r.stop(n, "a Background after a Scenario: put it before the first Scenario")
			}
			if state == background {
				r.stop(n, "a second Background: a file holds at most one")
			}
			state = background
		case strings.HasPrefix(trimmed, "Scenario:"):
			r.endScenario()
			r.startScenario(n, strings.Trim(trimmed[len("Scenario:"):], " \t"), tags)
			tags, tagsAt, state = nil, 0, scenario
		case isStep:
			if state == description {
				r.stop(n, "a step before any Background or Scenario")
			}
			if step == "" {
				r.stop(n, "the step has no text")
			}
			r.matchStep(n, step)
			if state == background {
				r.background = append(r.background, ScenarioStep{Text: step})
			} else {
				sc := &r.scenarios[len(r.scenarios)-1]
				sc.Steps = append(sc.Steps, ScenarioStep{Text: step})
			}
			if strings.HasSuffix(step, "with:") {
				withAt = n
			}
		case state == description:
		default:
			r.otherLine(n, trimmed, state == background && len(r.background) == 0 ||
				state == scenario && len(r.scenarios[len(r.scenarios)-1].Steps) == 0)
		}
	}
	if withAt > 0 {
		r.stop(withAt, "the step ends in with: but no doc string follows it on the next line")
	}
	if tagsAt > 0 {
		r.stop(tagsAt, "the tags are not right above a Scenario")
	}
	r.endScenario()
}

// otherLine refuses a line under a Scenario or a Background that is not a step. Gherkin reads one before the first step
// as a description, so each kind is refused by name: a step keyword in another case or followed by a tab, and a
// description. Gherkin refuses one after a step.
func (r *gherkinReader) otherLine(n int, trimmed string, beforeSteps bool) {
	word, rest, _ := strings.Cut(trimmed, " ")
	for _, k := range gherkinStepKeywords {
		k = strings.TrimSuffix(k, " ")
		if kw, _, tab := strings.Cut(word, "\t"); strings.EqualFold(kw, k) {
			switch {
			case kw != k:
				r.stop(n, "the step keyword %s is outside the subset: write %s", kw, k)
			case tab:
				r.stop(n, "a tab after the step keyword %s is outside the subset: write one space", k)
			case rest == "":
				r.stop(n, "the step has no text")
			}
		}
	}
	if beforeSteps {
		r.stop(n, "a description under a Scenario or a Background is outside the subset: write steps only")
	}
	r.stop(n, "the line is not a step, a tag, a comment or a keyword of the subset")
}

// gherkinStep returns the text of a step line, with its keyword and the space around it taken away.
func gherkinStep(trimmed string) (string, bool) {
	for _, k := range gherkinStepKeywords {
		if rest, ok := strings.CutPrefix(trimmed, k); ok {
			return strings.Trim(rest, " \t"), true
		}
	}
	return "", false
}

// docString reads the doc string that opens at line i and gives its content to the step read last. It returns the
// index of the closing line.
func (r *gherkinReader) docString(i int) int {
	open := r.lines[i]
	trimmed := strings.TrimLeft(open, " \t")
	if strings.Trim(trimmed[3:], " \t") != "" {
		r.stop(i+1, `a doc string with a content type is outside the subset: write """ alone`)
	}
	indent := len(open) - len(trimmed)
	var content []string
	for j := i + 1; j < len(r.lines); j++ {
		line := r.lines[j]
		lt := strings.TrimLeft(line, " \t")
		if rest, ok := strings.CutPrefix(lt, `"""`); ok {
			if strings.Trim(rest, " \t") != "" {
				r.stop(j+1, `text after the closing """ is outside the subset`)
			}
			doc := strings.Join(content, "\n")
			steps := &r.background
			if len(r.scenarios) > 0 {
				steps = &r.scenarios[len(r.scenarios)-1].Steps
			}
			(*steps)[len(*steps)-1].DocString = &doc
			return j
		}
		if len(line)-len(lt) < indent {
			line = lt
		} else {
			line = line[indent:]
		}
		const escaped = `\"\"\"`
		if strings.Count(line, escaped) > 1 {
			r.stop(j+1, `the line holds the escaped delimiter %s twice: Gherkin unescapes only the first`, escaped)
		}
		content = append(content, strings.Replace(line, escaped, `"""`, 1))
	}
	r.stop(i+1, "the doc string is not closed")
	return 0
}

// startScenario opens a scenario at line n and checks its tags: one id that no scenario read before has, and one
// level.
func (r *gherkinReader) startScenario(n int, name string, tags []string) {
	sc := Scenario{File: r.file, Name: name, Tags: slices.Clip(append([]string{}, tags...)), Operations: []string{}}
	var idTags, levels []string
	for _, t := range tags {
		switch {
		case scenarioIDTag.MatchString(t):
			idTags = append(idTags, t)
		case t == "@"+LevelAPI || t == "@"+LevelBrowser:
			levels = append(levels, t)
		}
	}
	switch len(idTags) {
	case 0:
		r.fail(n, "the scenario has no id tag, such as @S01")
	case 1:
		sc.ID = idTags[0][1:]
		if r.ids[sc.ID] {
			r.fail(n, "the scenario id %s is used twice: give each scenario its own id", sc.ID)
		}
		r.ids[sc.ID] = true
	default:
		r.fail(n, "the scenario has two id tags, %s and %s: give it one", idTags[0], idTags[1])
	}
	switch len(levels) {
	case 0:
		r.fail(n, "the scenario has no level tag: @api or @browser")
	case 1:
		sc.Level = levels[0][1:]
	default:
		r.fail(n, "the scenario has two level tags, %s and %s: give it one", levels[0], levels[1])
	}
	r.scenarios = append(r.scenarios, sc)
	r.openAt = n
}

// endScenario closes the scenario read last: as Gherkin compiles it, its steps are the Background's, then its own,
// and a scenario with no step of its own gets none of the Background's, so it is refused.
func (r *gherkinReader) endScenario() {
	if r.openAt == 0 {
		return
	}
	sc := &r.scenarios[len(r.scenarios)-1]
	if len(sc.Steps) == 0 {
		r.fail(r.openAt, "the scenario has no step")
	}
	r.openAt = 0
	sc.Steps = append(slices.Clone(r.background), sc.Steps...)
	for _, st := range sc.Steps {
		for _, p := range callSteps {
			if args, ok := p.Match(st.Text); ok && !slices.Contains(sc.Operations, args[0]) {
				sc.Operations = append(sc.Operations, args[0])
			}
		}
	}
}

// matchStep refuses a step whose text matches none of the given step patterns, and, given the contract's operations,
// a step that calls an operation not among them.
func (r *gherkinReader) matchStep(n int, text string) {
	if r.operations != nil {
		for _, p := range callSteps {
			if args, ok := p.Match(text); ok && !slices.Contains(r.operations, args[0]) {
				r.fail(n, "the step calls the operation %s, which is not in the binding contract: call one of %s", args[0], listIDs(r.operations))
			}
		}
	}
	if r.steps == nil || slices.ContainsFunc(r.steps, func(p StepPattern) bool { _, ok := p.Match(text); return ok }) {
		return
	}
	r.fail(n, `the step "%s" matches no step pattern`, text)
}

// ErrAnswerCheckInputs is CheckAnswer's error when it is not given the step patterns or the contract's operations: the
// caller's own failure, never the scenarios step's.
var ErrAnswerCheckInputs = errors.New("the answer check of the scenarios needs the step patterns and the binding contract's operations")

// CheckAnswer is the check of the scenarios step's answer that knows what its output's own check (Check) does not:
// the step patterns of the web leaf's realm (its file, pack.yaml scenarios.steps) and the binding contract's operation
// ids (APIContract.Operations). It is ReadAgainst with both lists, which must not be empty: without either it returns
// ErrAnswerCheckInputs. A blocked answer is not read. Odin runs it on the answer (change
// binding-contract-and-scenarios, CS-T16), and Gleipnir's ygg-submit follows ReadAgainst.
func (s Scenarios) CheckAnswer(steps []StepPattern, operations []string) error {
	if len(steps) == 0 || len(operations) == 0 {
		return ErrAnswerCheckInputs
	}
	if s.Blocked != nil {
		return nil
	}
	_, err := s.ReadAgainst(steps, operations)
	return err
}
