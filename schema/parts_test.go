package schema

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func part(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "parts", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func refuses(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want a refusal with %q, got none", want)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q lacks %q", err, w)
		}
	}
}

func TestALibraryListsTheLevelsItHolds(t *testing.T) {
	l, err := ParseLibrary("library.yaml", part(t, "library.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "jormungandr" || !l.Holds(LevelStep) || !l.Holds(LevelLoop) || l.Holds(LevelGraph) {
		t.Errorf("library = %+v", l)
	}
	for lv, f := range map[Level]string{LevelStep: "step.yaml", LevelLoop: "loop.yaml", LevelGraph: "graph.yaml"} {
		if ManifestFile(lv) != f {
			t.Errorf("ManifestFile(%s) = %s", lv, ManifestFile(lv))
		}
	}
	for name, text := range map[string]string{
		"a level twice":    "name: x\nlevels: [steps, steps]\n",
		"no level":         "name: x\nlevels: []\n",
		"an unknown level": "name: x\nlevels: [skills]\n",
		"a bad name":       "name: Bad_Name\nlevels: [steps]\n",
		"an unknown key":   "name: x\nlevels: [steps]\nowner: me\n",
		"two documents":    "name: x\nlevels: [steps]\n---\nname: y\n",
	} {
		if _, err := ParseLibrary("library.yaml", []byte(text)); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}

	r, err := ParseRef("jormungandr/spec-compliance")
	if err != nil || r.Library != "jormungandr" || r.Part != "spec-compliance" || r.String() != "jormungandr/spec-compliance" {
		t.Errorf("ref = %+v, %v", r, err)
	}
	for _, bad := range []string{"", "jormungandr", "jormungandr/", "/plan", "a/b/c", "Jorm/plan", "jormungandr/Plan", "jormungandr/a--b", "jormungandr/1a"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("ParseRef(%q) should refuse", bad)
		}
	}
}

func TestAStepIsAnAgentNodeWithoutItsPlace(t *testing.T) {
	s, err := ParseStep("step.yaml", part(t, "step.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "plan" || s.Role != "planner" || s.Prompt != "prompt.md" || !s.Scratch || s.When != WhenUIRealm ||
		s.Output != "ygg.plan/v1" || len(s.Input) != 6 || s.Skills[0] != "ponytail-review" || s.Params["turns"].Sets != "max_turns" {
		t.Errorf("step = %+v", s)
	}
	base := string(part(t, "step.yaml"))
	bad := map[string]string{
		"an unknown key":  base + "repo: .\n",
		"an id":           base + "id: plan\n",
		"a bad name":      strings.Replace(base, "name: plan", "name: Plan", 1),
		"a bad version":   strings.Replace(base, "1.0.0", "1.0", 1),
		"a path out":      strings.Replace(base, "prompt: prompt.md", "prompt: ../prompt.md", 1),
		"an absolute":     strings.Replace(base, "prompt: prompt.md", "prompt: /etc/passwd", 1),
		"no contract":     strings.Replace(base, "ygg.plan/v1", "ygg.nothing/v1", 1),
		"another when":    strings.Replace(base, "ui-realm", "always", 1),
		"no role":         strings.Replace(base, "role: planner\n", "", 1),
		"a bad timeout":   base + "timeout: soon\n",
		"zero max_turns":  base + "max_turns: 0\n",
		"a written field": base + "max_turns: 10\n",
		"a bad default":   strings.Replace(base, "default: 40", "default: 90", 1),
		"kind misfit":     strings.Replace(base, "{kind: duration, default: 30m, sets: timeout}", "{kind: count, default: 3, min: 1, max: 5, sets: timeout}", 1),
	}
	for name, text := range bad {
		if _, err := ParseStep("step.yaml", []byte(text)); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}
	// A role set by a parameter needs no role in the file.
	byParam := strings.Replace(base, "role: planner\n", "", 1) + "  who: { kind: role, default: planner, sets: role }\n"
	if _, err := ParseStep("step.yaml", []byte(byParam)); err != nil {
		t.Errorf("a role set by a parameter: %v", err)
	}
	// A step with output ygg.review/v1 may set scratch: whether it is used as a reviewer is the resolver's to check.
	review := strings.Replace(base, "ygg.plan/v1", "ygg.review/v1", 1)
	if _, err := ParseStep("step.yaml", []byte(review)); err != nil {
		t.Errorf("a review step: %v", err)
	}
}

func TestALoopKeepsItsCheckLadderOutOfReach(t *testing.T) {
	l, err := ParseLoop("loop.yaml", part(t, "loop.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if l.Implementer != "leaf" || l.MaxTurns != 60 || time.Duration(l.Timeout) != 30*time.Minute || !l.Switches["strict"] ||
		l.Params["attempts"].Kind != ParamCount || l.Params["reviewers"].Kind != ParamSteps || l.Attempts != 0 || l.Reviewers != nil {
		t.Errorf("loop = %+v", l)
	}
	base := string(part(t, "loop.yaml"))
	// No field of the check ladder exists.
	for _, k := range []string{"checks: [build]\n", "acceptance: [build]\n", "gate: plan\n", "prompt: p.md\n", "realm: leaf\n"} {
		if _, err := ParseLoop("loop.yaml", []byte(base+k)); err == nil {
			t.Errorf("%q should be refused", k)
		}
	}
	reviewers := "reviewers:\n  - { id: a, step: jormungandr/spec-compliance }\n  - { id: b, step: jormungandr/quality }\n"
	noReviewParam := strings.Join(strings.Split(base, "\n  reviewers:")[:1], "") // up to the reviewers param
	ok := noReviewParam + "\n" + reviewers
	if _, err := ParseLoop("loop.yaml", []byte(ok)); err != nil {
		t.Fatalf("written reviewers: %v", err)
	}
	cases := map[string][2]string{
		"attempts written and set":  {base + "attempts: 3\n", "attempts"},
		"reviewers written and set": {base + reviewers, "reviewers"},
		"duplicate reviewer ids":    {noReviewParam + "\nreviewers:\n  - { id: a, step: jormungandr/spec-compliance }\n  - { id: a, step: jormungandr/quality }\n", "used twice"},
		"a bad reviewer ref":        {noReviewParam + "\nreviewers:\n  - { id: a, step: nope }\n", "part reference"},
		"no reviewers":              {noReviewParam, "reviewers is missing"},
		"a bad implementer":         {strings.Replace(base, "implementer: leaf", "implementer: somewhere", 1), "implementer"},
		"no implementer":            {strings.Replace(base, "implementer: leaf\n", "", 1), "implementer is missing"},
		"colliding default ids":     {strings.Replace(base, "jormungandr/simplicity", "other/quality", 1), "twice"},
		"a bad output":              {strings.Replace(base, "ygg.implement/v1", "ygg.x/v1", 1), "not a contract"},
		"a non-boolean switch":      {strings.Replace(base, "strict: true", "strict: 1", 1), ""},
		"a switch set and written":  {base + "  s: { kind: switch, default: true, sets: switches.strict }\n", "switches.strict"},
	}
	for name, c := range cases {
		_, err := ParseLoop("loop.yaml", []byte(c[0]))
		if err == nil {
			t.Errorf("%s: want a refusal", name)
			continue
		}
		if !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: error %q lacks %q", name, err, c[1])
		}
	}
	// The implementer may be a step, and a step parameter may set it; a switch parameter sets a switch not written.
	step := strings.Replace(base, "implementer: leaf", "implementer: jormungandr/implementer", 1)
	if _, err := ParseLoop("loop.yaml", []byte(step)); err != nil {
		t.Errorf("a step implementer: %v", err)
	}
	viaParam := strings.Replace(base, "implementer: leaf\n", "", 1) +
		"  who: { kind: step, default: jormungandr/implementer, sets: implementer }\n  fast: { kind: switch, default: false, sets: switches.fast }\n"
	if _, err := ParseLoop("loop.yaml", []byte(viaParam)); err != nil {
		t.Errorf("implementer and switch set by parameters: %v", err)
	}
}

func TestNoParameterSetsAGuardrail(t *testing.T) {
	for _, field := range []string{"gate", "checks", "realm", "input", "output", "prompt", "scratch", "when",
		"read_only", "kind", "reruns", "deviation_from", "back_to", "acceptance", "generated", "repo", "run", "from", "to",
		"leaves", "over", "assemble", "render", "nodes", "name", "version", "params"} {
		step := string(part(t, "step.yaml")) + "  g: { kind: switch, default: true, sets: " + field + " }\n"
		_, err := ParseStep("step.yaml", []byte(step))
		refuses(t, err, "parameter g of step plan sets "+field+", which no parameter may set")
		loop := string(part(t, "loop.yaml")) + "  g: { kind: switch, default: true, sets: " + field + " }\n"
		_, err = ParseLoop("loop.yaml", []byte(loop))
		refuses(t, err, "parameter g of loop implement sets "+field+", which no parameter may set")
	}
	// A loop's implementer: leaf is no parameter's value.
	leaf := strings.Replace(string(part(t, "loop.yaml")), "implementer: leaf\n", "", 1) +
		"  who: { kind: step, default: leaf, sets: implementer }\n"
	if _, err := ParseLoop("loop.yaml", []byte(leaf)); err == nil {
		t.Error("a parameter's implementer leaf should be refused")
	}
	// A loop-only field is no step's.
	_, err := ParseStep("step.yaml", []byte(string(part(t, "step.yaml"))+"  a: { kind: count, default: 3, min: 1, max: 5, sets: attempts }\n"))
	refuses(t, err, "sets attempts, which no parameter may set")
	_, err = ParseLoop("loop.yaml", []byte(strings.Replace(string(part(t, "loop.yaml")), "sets: attempts", "sets: max_tokens", 1)))
	refuses(t, err, "sets max_tokens, which a count parameter cannot set")
}

func TestParamValueNormalises(t *testing.T) {
	one, ten := 1, 10
	count := Param{Kind: ParamCount, Min: &one, Max: &ten}
	for in, want := range map[any]int{3: 3, 3.0: 3, "4": 4, int64(10): 10} {
		if v, err := count.Value(in); err != nil || v != want {
			t.Errorf("count %v = %v, %v", in, v, err)
		}
	}
	for _, in := range []any{0, 11, 2.5, "x", true, nil} {
		if _, err := count.Value(in); err == nil {
			t.Errorf("count %v should be refused", in)
		}
	}
	if _, err := (Param{Kind: ParamCount}).Value(3); err == nil {
		t.Error("a count with no bounds should be refused")
	}
	if v, err := (Param{Kind: ParamTokens}).Value(0); err != nil || v != 0 {
		t.Errorf("tokens 0 = %v, %v", v, err)
	}
	if _, err := (Param{Kind: ParamTokens}).Value(-1); err == nil {
		t.Error("tokens -1 should be refused")
	}
	if v, err := (Param{Kind: ParamDuration}).Value("90s"); err != nil || v != Duration(90*time.Second) {
		t.Errorf("duration = %v, %v", v, err)
	}
	for _, in := range []any{"0s", "soon", 5, Duration(0)} {
		if _, err := (Param{Kind: ParamDuration}).Value(in); err == nil {
			t.Errorf("duration %v should be refused", in)
		}
	}
	if v, err := (Param{Kind: ParamRole}).Value("planner"); err != nil || v != "planner" {
		t.Errorf("role = %v, %v", v, err)
	}
	if _, err := (Param{Kind: ParamRole}).Value("Planner"); err == nil {
		t.Error("a bad role should be refused")
	}
	if v, err := (Param{Kind: ParamSwitch}).Value(false); err != nil || v != false {
		t.Errorf("switch = %v, %v", v, err)
	}
	if _, err := (Param{Kind: ParamSwitch}).Value("maybe"); err == nil {
		t.Error("a bad switch should be refused")
	}
	for _, k := range []ParamKind{ParamStep, ParamLoop, ParamGraph} {
		if v, err := (Param{Kind: k}).Value("a/b"); err != nil || v != "a/b" {
			t.Errorf("%s = %v, %v", k, v, err)
		}
		if _, err := (Param{Kind: k}).Value("a--b"); err == nil {
			t.Errorf("%s: a bad ref should be refused", k)
		}
	}
	got, err := (Param{Kind: ParamSteps}).Value([]any{"a/b", "a/c"})
	if l, _ := got.([]string); err != nil || len(l) != 2 || l[1] != "a/c" {
		t.Errorf("steps = %v, %v", got, err)
	}
	if got, err := (Param{Kind: ParamSteps}).Value("a/b,a/c"); err != nil || len(got.([]string)) != 2 {
		t.Errorf("steps from text = %v, %v", got, err)
	}
	for _, in := range []any{[]any{}, []any{"nope"}, []any{3}, 3} {
		if _, err := (Param{Kind: ParamSteps}).Value(in); err == nil {
			t.Errorf("steps %v should be refused", in)
		}
	}
}

func TestALoopStaysWithinTheGraphsBounds(t *testing.T) {
	base := string(part(t, "loop.yaml"))
	noReviewParam := strings.Split(base, "\n  reviewers:")[0]
	six := ""
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		six += "  - {id: " + n + ", step: jormungandr/s" + n + "}\n"
	}
	noAttemptsParam := strings.Replace(base, "  attempts: {kind: count, default: 3, min: 1, max: 10, sets: attempts}\n", "", 1)
	sixRefs := "jormungandr/sa, jormungandr/sb, jormungandr/sc, jormungandr/sd, jormungandr/se, jormungandr/sf"
	cases := map[string][2]string{
		"attempts above 10":     {strings.Replace(noAttemptsParam, "max_turns: 60", "max_turns: 60\nattempts: 11", 1), "attempts"},
		"attempts below 1":      {strings.Replace(noAttemptsParam, "max_turns: 60", "max_turns: 60\nattempts: 0", 1), "attempts"},
		"six reviewers written": {noReviewParam + "\nreviewers:\n" + six, "reviewers"},
		"attempts param max 50": {strings.Replace(base, "max: 10", "max: 50", 1), "parameter attempts of implement: max 50 is above 10"},
		"attempts param min 0":  {strings.Replace(base, "min: 1", "min: 0", 1), "parameter attempts of implement: min 0 is below 1"},
		"six default reviewers": {noReviewParam + "\n  reviewers:\n    kind: steps\n    default: [" + sixRefs + "]\n    sets: reviewers\n", "parameter reviewers of implement: its default holds 6 steps, above 5"},
		"one part twice":        {noReviewParam + "\n  reviewers:\n    kind: steps\n    default: [jormungandr/quality, other/quality]\n    sets: reviewers\n", "parameter reviewers of implement: its default holds the part quality twice, so their ids would collide"},
	}
	for name, c := range cases {
		_, err := ParseLoop("loop.yaml", []byte(c[0]))
		if err == nil {
			t.Errorf("%s: want a refusal", name)
			continue
		}
		if !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: error %q lacks %q", name, err, c[1])
		}
	}
}

// A steps value from --set comes as text: each reference is trimmed, and an empty one is refused (PL-T01 review M7).
func TestAStepsValueGivenAsTextIsTrimmed(t *testing.T) {
	got, err := (Param{Kind: ParamSteps}).Value(" a/b , a/c\t")
	if l, _ := got.([]string); err != nil || !slices.Equal(l, []string{"a/b", "a/c"}) {
		t.Errorf("steps from text with spaces = %q, %v", got, err)
	}
	for _, in := range []string{"a/b,,a/c", "a/b, ", ",a/b", " "} {
		_, err := (Param{Kind: ParamSteps}).Value(in)
		if err == nil || !strings.Contains(err.Error(), "is empty") {
			t.Errorf("steps %q: want a refusal of an empty reference, got %v", in, err)
		}
	}
}

// Reviewers a steps value gives a loop take their step's part name as id; two of one part name, or more than a loop
// may have, are refused (PL-T01 review M2). ParseLoop's default and the resolver's value share the rule.
func TestReviewersFromStepsTakeTheirPartNames(t *testing.T) {
	got, err := ReviewersFromSteps([]string{"jormungandr/quality", "other/spec-compliance"})
	want := []LoopReviewer{{ID: "quality", Step: "jormungandr/quality"}, {ID: "spec-compliance", Step: "other/spec-compliance"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("ReviewersFromSteps = %+v, %v; want %+v", got, err, want)
	}
	if _, err := ReviewersFromSteps([]string{"jormungandr/quality", "other/quality"}); err == nil || !strings.Contains(err.Error(), "the part quality twice, so their ids would collide") {
		t.Errorf("two steps of one part name: %v", err)
	}
	six := []string{"j/a", "j/b", "j/c", "j/d", "j/e", "j/f"}
	if _, err := ReviewersFromSteps(six); err == nil || !strings.Contains(err.Error(), "holds 6 steps, above 5") {
		t.Errorf("six steps: %v", err)
	}
}
