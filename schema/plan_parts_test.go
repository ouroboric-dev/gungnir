package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// partTask is one task of a plan in the tests: its number, its repository and the tasks it depends on, as JSON.
func partTask(n int, repository string, dependsOn ...int) string {
	ids := []string{}
	for _, d := range dependsOn {
		ids = append(ids, fmt.Sprintf(`"shop-T%03d"`, d))
	}
	return fmt.Sprintf(`{"id":"shop-T%03d","title":"Task %d","criteria":["One thing.","Another."],"named_test":"a_test.go:TestA",`+
		`"layer":%q,"size":"S","depends_on":[%s],"text":"Do it."}`, n, n, repository, strings.Join(ids, ","))
}

// partsPlan is a plan of the tasks given; parts is the list of its parts as JSON, or "" for a plan without the key.
func partsPlan(parts string, tasks ...string) string {
	out := `{"title":"Shop","slug":"shop","goal":"A price.","decisions":[],"risks":[],"tasks":[` + strings.Join(tasks, ",") + `]`
	if parts != "" {
		out += `,"parts":` + parts
	}
	return out + "}"
}

func planPart(repository string, needs ...string) string {
	return fmt.Sprintf(`{"repository":%q,"alone":"Nothing reads it yet.","needs":[%s]}`, repository, strings.Join(needs, ","))
}

func planNeed(repository, more string) string {
	return fmt.Sprintf(`{"repository":%q,"reason":"It reads the price."%s}`, repository, more)
}

func partList(ps ...string) string { return "[" + strings.Join(ps, ",") + "]" }

func TestPlanParts(t *testing.T) {
	three := partList(
		planPart("repos/api"),
		planPart("repos/web", planNeed("repos/api", `,"live":"The price route, since the page calls it."`)),
		planPart("tools/report", planNeed("repos/api", `,"files":["openapi.yaml","docs/price.md"]`), planNeed("repos/web", "")))
	threeTasks := []string{partTask(1, "repos/api"), partTask(2, "repos/web", 1), partTask(3, "tools/report", 1, 2), partTask(4, "repos/api", 1)}
	for name, text := range map[string]string{
		"three parts":             partsPlan(three, threeTasks...),
		"one part":                partsPlan(partList(planPart("repos/api")), partTask(1, "repos/api")),
		"the project itself":      partsPlan(partList(planPart(".")), partTask(1, ".")),
		"no parts, one leaf":      partsPlan("", partTask(1, "repos/api")),
		"no parts, two leaves":    partsPlan("", partTask(1, "repos/api"), partTask(2, "repos/web", 1)),
		"a list of needs twice":   partsPlan(partList(planPart("a"), planPart("b", planNeed("a", `,"files":["x"]`), planNeed("a", `,"live":"It runs."`))), partTask(1, "a"), partTask(2, "b")),
		"20 files":                partsPlan(partList(planPart("a"), planPart("b", planNeed("a", needFiles(20)))), partTask(1, "a"), partTask(2, "b")),
		"a depends_on of no task": partsPlan(partList(planPart("a"), planPart("b")), partTask(1, "a"), partTask(2, "b", 9)), // readiness's to refuse
		"a dotted file":           partsPlan(partList(planPart("a"), planPart("b", planNeed("a", `,"files":["a..b/.env.example"]`))), partTask(1, "a"), partTask(2, "b")),
	} {
		p, err := Decode[Plan](ContractPlan, []byte(text))
		if err != nil {
			t.Errorf("%s: Decode() = %v", name, err)
			continue
		}
		if out, err := json.Marshal(p); err != nil || string(out) != text {
			t.Errorf("%s: the plan changed, %v\n in: %s\nout: %s", name, err, text, out)
		}
	}

	p, err := Decode[Plan](ContractPlan, []byte(partsPlan(three, threeTasks...)))
	if err != nil {
		t.Fatal(err)
	}
	want := []Part{
		{Repository: "repos/api", Alone: "Nothing reads it yet.", Needs: []Need{}},
		{Repository: "repos/web", Alone: "Nothing reads it yet.", Needs: []Need{
			{Repository: "repos/api", Reason: "It reads the price.", Live: "The price route, since the page calls it."}}},
		{Repository: "tools/report", Alone: "Nothing reads it yet.", Needs: []Need{
			{Repository: "repos/api", Reason: "It reads the price.", Files: []string{"openapi.yaml", "docs/price.md"}},
			{Repository: "repos/web", Reason: "It reads the price."}}},
	}
	if !reflect.DeepEqual(p.Parts, want) {
		t.Errorf("Parts = %+v, want %+v", p.Parts, want)
	}

	// A planner that is blocked may leave a half-made plan: its content is not judged.
	blocked := strings.TrimSuffix(partsPlan(partList(planPart("a")), partTask(1, "b")), "}") + `,"blocked":{"reason":"The spec lacks the price."}}`
	if _, err := Decode[Plan](ContractPlan, []byte(blocked)); err != nil {
		t.Errorf("a blocked plan: Decode() = %v", err)
	}
}

// needFiles is the key files of a need with n paths.
func needFiles(n int) string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf(`"f%d"`, i)
	}
	return `,"files":[` + strings.Join(names, ",") + "]"
}

func TestPlanPartsRefusals(t *testing.T) {
	ab := []string{partTask(1, "repos/a"), partTask(2, "repos/b")}
	abc := append(ab[:2:2], partTask(3, "repos/c"))
	for name, c := range map[string]struct {
		parts string
		tasks []string
		want  []string
	}{
		"a repository twice": {partList(planPart("repos/a"), planPart("repos/b"), planPart("repos/a")), ab, []string{"repos/a", "twice", "join them"}},
		"a part with no task": {partList(planPart("repos/a"), planPart("repos/b"), planPart("repos/c")), ab,
			[]string{"repos/c", "no task", "leave the part out"}},
		"a task's repository with no part": {partList(planPart("repos/a")), ab, []string{"repos/b", "shop-T002", "no part", "add one"}},
		"a need of the part itself":        {partList(planPart("repos/a", planNeed("repos/a", "")), planPart("repos/b")), ab, []string{"repos/a", "itself", "take that need out"}},
		"a need of no part":                {partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/x", ""))), ab, []string{"repos/b", "repos/x", "no part", "add that part"}},
		"a ring of two": {partList(planPart("repos/a", planNeed("repos/b", "")), planPart("repos/b", planNeed("repos/a", ""))), ab,
			[]string{`"repos/a" needs "repos/b" needs "repos/a"`, "two requests", "blocked"}},
		"a ring behind a part": {partList(planPart("repos/a", planNeed("repos/b", "")), planPart("repos/b", planNeed("repos/c", "")), planPart("repos/c", planNeed("repos/b", ""))), abc,
			[]string{`"repos/b" needs "repos/c" needs "repos/b"`, "two requests", "blocked"}},
		"a task that depends on a part with no need": {partList(planPart("repos/a"), planPart("repos/b")),
			[]string{partTask(1, "repos/a"), partTask(2, "repos/b", 1)}, []string{"repos/b", "repos/a", "shop-T001", "shop-T002", "no need", `add "repos/a" to its needs, or drop the dependency`}},
		"a task that depends against the need": {partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", ""))),
			[]string{partTask(1, "repos/a", 2), partTask(2, "repos/b")}, []string{"repos/a", "repos/b", "shop-T001", "shop-T002", "no need"}},
		"a task that depends on the first part of its first part": {
			partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", "")), planPart("repos/c", planNeed("repos/b", ""))),
			[]string{partTask(1, "repos/a"), partTask(2, "repos/b"), partTask(3, "repos/c", 1)}, []string{"repos/c", "repos/a", "no need"}},
	} {
		text := partsPlan(c.parts, c.tasks...)
		if err := Validate(ContractPlan, []byte(text)); err != nil {
			t.Errorf("%s: the schema refuses it, so CheckParts is not what is tested: %v", name, err)
			continue
		}
		var p Plan
		if err := json.Unmarshal([]byte(text), &p); err != nil {
			t.Fatal(err)
		}
		_, decoded := Decode[Plan](ContractPlan, []byte(text))
		for from, err := range map[string]error{"CheckParts": CheckParts(p), "Decode": decoded} {
			if err == nil {
				t.Errorf("%s: %s() passes", name, from)
				continue
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%s: %s() = %v, want it to hold %q", name, from, err, w)
				}
			}
		}
	}

	// The paths in files. The message names the part, and for a file of git the rule itself.
	for _, file := range append(slices.Clone(badFiles), gitFiles...) {
		p := filePlan(file)
		err := CheckParts(p)
		if err == nil || !strings.Contains(err.Error(), "repos/b") {
			t.Errorf("the file %q: CheckParts() = %v, want an error with repos/b", file, err)
			continue
		}
		if strings.ContainsAny(err.Error(), "\x00\x1b\n\u0085") {
			t.Errorf("the file %q: the message holds a control character: %q", file, err)
		}
		if named := strings.Contains(err.Error(), `starts with ".git"`); named != slices.Contains(gitFiles, file) {
			t.Errorf("the file %q: CheckParts() = %v; the rule of .git is named: %v", file, err, named)
		}
	}

	// CheckParts holds the bound of the schema too, for a plan that was not decoded.
	var many Plan
	if err := json.Unmarshal([]byte(partsPlan(partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", needFiles(21)))), ab...)), &many); err != nil {
		t.Fatal(err)
	}
	if err := CheckParts(many); err == nil || !strings.Contains(err.Error(), "repos/b") || !strings.Contains(err.Error(), "21") {
		t.Errorf("21 files: CheckParts() = %v, want an error with repos/b and 21", err)
	}

	// The form is the schema's.
	for name, parts := range map[string]string{
		"21 files":         partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", needFiles(21)))),
		"no parts at all":  `[]`,
		"an empty files":   partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", `,"files":[]`))),
		"a file twice":     partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", `,"files":["x","x"]`))),
		"an empty live":    partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", `,"live":""`))),
		"live as a switch": partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", `,"live":true`))),
		"an empty alone":   partList(planPart("repos/a"), `{"repository":"repos/b","alone":"","needs":[]}`),
		"an empty reason":  partList(planPart("repos/a"), planPart("repos/b", `{"repository":"repos/a","reason":""}`)),
		"no alone":         partList(planPart("repos/a"), `{"repository":"repos/b","needs":[]}`),
		"no needs":         partList(planPart("repos/a"), `{"repository":"repos/b","alone":"It is new."}`),
		"no reason":        partList(planPart("repos/a"), planPart("repos/b", `{"repository":"repos/a"}`)),
		"another key":      partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", `,"branch":"main"`))),
	} {
		var ve *ValidationError
		if err := Validate(ContractPlan, []byte(partsPlan(parts, ab...))); !errors.As(err, &ve) {
			t.Errorf("%s: Validate() = %v, want a *ValidationError", name, err)
		}
	}
}

// Files that no need may name: badFiles are no plain path, and gitFiles are git's own by their name.
var (
	badFiles = []string{"/etc/passwd", "..", "../x", "a/../x", "a/..", ".", "./x", "a/./b", "a//b", "a/", `a\b`, "a\x00b", "a\x1bb", "a\nb",
		"a\n", "a\x7fb", "a\u0085b"}
	gitFiles = []string{".git", ".git/config", ".gitmodules", ".github/workflows/ci.yml", ".GIT/config"}
)

// filePlan is a sound plan but for the file that its second part names.
func filePlan(file string) Plan {
	return Plan{Tasks: []PlanTask{{ID: "shop-T001", Layer: "repos/a"}, {ID: "shop-T002", Layer: "repos/b"}},
		Parts: []Part{{Repository: "repos/a"}, {Repository: "repos/b", Needs: []Need{{Repository: "repos/a", Files: []string{file}}}}}}
}

// A planner repairs its plan once, so it is told every fault at once, one on a line.
func TestPlanPartsTellsEveryFault(t *testing.T) {
	need := func(repository string, files ...string) Need { return Need{Repository: repository, Files: files} }
	for name, c := range map[string]struct {
		plan Plan
		want []string // what each line holds, in order
	}{
		"parts and needs": {Plan{
			Tasks: []PlanTask{{ID: "x-T001", Layer: "a"}, {ID: "x-T002", Layer: "d"}, {ID: "x-T003", Layer: "d", DependsOn: []string{"x-T001"}}},
			Parts: []Part{{Repository: "a", Needs: []Need{need("a"), need("z")}}, {Repository: "b", Needs: []Need{need("a", "../x", ".github/y")}}}},
			[]string{`"d" of the task x-T002 has no part`, `"a" needs itself`, `"a" needs "z"`, `"b" has no task`, `"../x"`, `".github/y"`}},
		"dependencies": {Plan{
			Tasks: []PlanTask{{ID: "x-T001", Layer: "a"}, {ID: "x-T002", Layer: "b", DependsOn: []string{"x-T001"}}, {ID: "x-T003", Layer: "c", DependsOn: []string{"x-T001", "x-T002"}}},
			Parts: []Part{{Repository: "a"}, {Repository: "b"}, {Repository: "c", Needs: []Need{need("b")}}}},
			[]string{"x-T002 depends on x-T001", "x-T003 depends on x-T001"}},
	} {
		err := CheckParts(c.plan)
		if err == nil {
			t.Errorf("%s: CheckParts() passes", name)
			continue
		}
		lines := strings.Split(err.Error(), "\n")
		if len(lines) != len(c.want) {
			t.Errorf("%s: %d faults, want %d:\n%v", name, len(lines), len(c.want), err)
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(lines[i], w) {
				t.Errorf("%s: line %d is %q, want it to hold %q", name, i+1, lines[i], w)
			}
		}
	}
}

// The message of a ring names the parts of the ring, and not the one that led to it.
func TestPlanPartsNamesTheRingAlone(t *testing.T) {
	p := Plan{Tasks: []PlanTask{{ID: "x-T001", Layer: "lead"}, {ID: "x-T002", Layer: "b"}, {ID: "x-T003", Layer: "c"}},
		Parts: []Part{{Repository: "lead", Needs: []Need{{Repository: "b"}}}, {Repository: "b", Needs: []Need{{Repository: "c"}}},
			{Repository: "c", Needs: []Need{{Repository: "b"}}}}}
	if err := CheckParts(p); err == nil || !strings.Contains(err.Error(), `"b" needs "c" needs "b"`) || strings.Contains(err.Error(), "lead") {
		t.Errorf("CheckParts() = %v, want the ring of b and c without lead", err)
	}
}

// The search for a ring looks at a part once: with 200 parts that each need all earlier ones, a search of every path
// would not end.
func TestPlanPartsOfTheMostNeeds(t *testing.T) {
	var p Plan
	for i := range 200 {
		part := Part{Repository: fmt.Sprintf("r%d", i)}
		for j := range i {
			part.Needs = append(part.Needs, Need{Repository: fmt.Sprintf("r%d", j)})
		}
		p.Parts = append([]Part{part}, p.Parts...)
		p.Tasks = append(p.Tasks, PlanTask{ID: fmt.Sprintf("x-T%03d", i), Layer: part.Repository})
	}
	done := make(chan error, 1)
	go func() { done <- CheckParts(p) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("CheckParts() = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("CheckParts() does not end")
	}
}

// ygg-submit judges a plan by its schema alone, so the pattern of files refuses there what a pattern can say simply. It
// never refuses a file that CheckParts takes; dot folders and .git are left to CheckParts and the description.
func TestTheSchemaOfFilesAgreesWithCheckParts(t *testing.T) {
	leftToCheck := append([]string{"..", "../x", "a/../x", "a/..", ".", "./x", "a/./b"}, gitFiles...)
	good := []string{"x", "a/b.go", "a..b/.env.example", ".env", "docs/a b.md", "docs/é.md", "a/.github"}
	for _, file := range slices.Concat(good, badFiles, gitFiles) {
		quoted, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		text := partsPlan(partList(planPart("repos/a"), planPart("repos/b", planNeed("repos/a", `,"files":[`+string(quoted)+`]`))),
			partTask(1, "repos/a"), partTask(2, "repos/b"))
		schema, check := Validate(ContractPlan, []byte(text)) == nil, CheckParts(filePlan(file)) == nil
		if check != slices.Contains(good, file) {
			t.Errorf("the file %q: CheckParts takes it: %v", file, check)
		}
		if want := check || slices.Contains(leftToCheck, file); schema != want {
			t.Errorf("the file %q: the schema takes it: %v, want %v", file, schema, want)
		}
	}
}

// What the schema cannot check, its descriptions say, since a session sees nothing else before it ends.
func TestThePlanSchemaSaysTheRulesOfParts(t *testing.T) {
	raw, err := fs.ReadFile(SchemaFS(), "plan.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"only when its own part names that part in needs, directly", `no \"..\"`, `not start with \".git\"`, "two requests", "blocked"} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("plan.schema.json does not say %q", w)
		}
	}
}
