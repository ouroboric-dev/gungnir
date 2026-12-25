package layers

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

const (
	baseline     = "hvergelmir/baseline.yaml"
	guarded      = "guarded: [.github/workflows/**, guardrails.yaml, standards/**]\n"
	noDirection  = "images.max_size: no direction is known for this number"
	loosensInLow = "low:standards/hvergelmir/baseline.yaml: images.min_age_days: 7 loosens 14 (top)"
)

// dataChain is a chain of levels, each with one data file; a level with no text has no standards folder.
func dataChain(file string, texts ...string) []Level {
	names := []string{"top", "mid", "low"}
	if len(texts) == 2 {
		names = []string{"top", "low"}
	}
	var chain []Level
	for i, text := range texts {
		files := map[string]string{}
		if text != "" {
			files[file] = text
		}
		chain = append(chain, level(names[i], files))
	}
	return chain
}

// TestData and TestDataThreeLevels hold the twelve cases of data of the company's script, under its names.
func TestData(t *testing.T) {
	for _, c := range []struct {
		name, file, top, low string
		want                 []string
	}{
		{"a list drops an entry", baseline, guarded, "guarded: [.github/workflows/**, guardrails.yaml]\n", []string{
			"low:standards/hvergelmir/baseline.yaml: guarded: drops standards/** from top"}},
		{"a narrower glob is a drop", baseline, guarded, "guarded: [.github/workflows/ci.yml, guardrails.yaml, standards/**]\n", []string{
			"guarded: drops .github/workflows/** from top"}},
		{"a limit loosened", baseline, guarded + "images: {min_age_days: 14}\n", guarded + "images: {min_age_days: 7}\n", []string{loosensInLow}},
		{"a limit tightened", baseline, guarded + "images: {min_age_days: 14}\n", guarded + "images: {min_age_days: 21}\n", nil},
		{"a number with no direction", baseline, guarded + "images: {max_size: 5}\n", guarded + "images: {max_size: 6}\n", []string{noDirection + " (6 below 5 in top)"}},
		{"a number with no direction, equal", baseline, guarded + "images: {max_size: 5}\n", guarded + "images: {max_size: 5}\n", nil},
		{"absent keys", baseline, guarded + "images: {min_age_days: 14}\n", guarded, nil},
		{"absent folders", baseline, guarded, "", nil},
		{"exceptions never merge", "urd/exceptions.yaml", "- id: EX-2026-001\n  scope: [a]\n", "- id: EX-2026-009\n  scope: [b]\n", nil},
		{"a file that does not parse", baseline, guarded, "guarded: [a\n", []string{"low:standards/hvergelmir/baseline.yaml: does not parse"}},
		{"scalars and types", "x.yaml", "mode: strict\nlist: [a]\n", "mode: loose\nlist: b\n", []string{
			"x.yaml: list: is a scalar, not a list like the one in top", "x.yaml: mode: loose differs from strict (top)"}},

		{"the same limit in another file has no direction", "x.yaml", "images: {min_age_days: 14}\n", "images: {min_age_days: 21}\n", []string{"no direction is known"}},
		{"a whole file of another kind", "x.yaml", "[a]\n", "a: 1\n", []string{"x.yaml: is a mapping, not a list like the one in top"}},
		{"nothing is a value", "x.yaml", "a: 1\nb:\n", "a:\nb: 1\n", []string{"a: null differs from 1 (top)", "b: 1 differs from null (top)"}},
		{"an entry that is a mapping", "x.yaml", "l: [{b: 1, a: x}, [2]]\n", "l: [[3], {a: x, b: 1.0}]\n", []string{"l: drops [2] from top"}},
		{"an empty file holds nothing", "x.yaml", "a: 1\n", "# a\n", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, problems := checkData(dataChain(c.file, c.top, c.low))
			expect(t, problems, c.want...)
		})
	}
	t.Run("absent files", func(t *testing.T) {
		chain := dataChain(baseline, guarded, guarded)
		chain[0].Files["standards/other/x.yaml"] = []byte("a: 1\n")
		merged, problems := checkData(chain)
		expect(t, problems)
		if merged["other/x.yaml"] == nil {
			t.Error("the file of the layer above is not inherited")
		}
	})
	t.Run("data ok (the real baselines)", func(t *testing.T) {
		chain := []Level{readLevel(t, "testdata/real/ouroboric", "ouroboric"), readLevel(t, "testdata/real/yggdrasil", "yggdrasil")}
		merged, problems := checkData(chain)
		expect(t, append(problems, checkOdd(chain)...))
		if merged[baseline] == nil || len(merged[baseline].Map["guarded"].List) != 5 {
			t.Errorf("merged = %v", merged)
		}
	})
}

func TestDataThreeLevels(t *testing.T) {
	images := func(days int) string { return fmt.Sprintf("%simages: {min_age_days: %d}\n", guarded, days) }
	for _, c := range []struct {
		name, file, top, mid, low string
		want                      []string
	}{
		{"a number tightened in the middle", baseline, images(14), images(21), images(15), []string{"images.min_age_days: 15 loosens 21 (mid)"}},
		{"a middle level omits a key", baseline, images(14), guarded, images(14), nil},
		{"a middle level omits a key, and the lowest loosens", baseline, images(14), guarded, images(7), []string{"images.min_age_days: 7 loosens 14 (top)"}},
		{"a list grown in the middle", "x.yaml", "g: [a]\n", "g: [a, b]\n", "g: [a]\n", []string{"g: drops b from mid"}},
		{"a middle level with no file", baseline, images(14), "", images(7), []string{"7 loosens 14 (top)"}},
		{"a loosened limit does not become the limit", baseline, images(14), images(7), images(10), []string{
			"mid:standards/hvergelmir/baseline.yaml: images.min_age_days: 7 loosens 14 (top)", "low:standards/hvergelmir/baseline.yaml: images.min_age_days: 10 loosens 14 (top)"}},
		{"a file that is no strict YAML is not compared, and hides nothing", baseline, images(14), "a: 1\na: 2\n", images(7), []string{
			"mid:standards/hvergelmir/baseline.yaml: does not parse", "7 loosens 14 (top)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, problems := checkData(dataChain(c.file, c.top, c.mid, c.low))
			expect(t, problems, c.want...)
		})
	}
}

func TestDataNumbers(t *testing.T) {
	const limit = "images.min_age_days: "
	for _, c := range []struct{ above, below, want string }{
		{"14", "14.0", ""},
		{"14.0", "14", ""},
		{"14", "1.4e+1", ""},
		{"14", `"14"`, limit + `"14" differs from 14 (top)`},
		{`"14"`, "14", limit + `14 differs from "14" (top)`},
		{"14", "true", limit + "true differs from 14 (top)"},
		{"1", "true", limit + "true differs from 1 (top)"},
		{"14", "13.9", limit + "13.9 loosens 14 (top)"},
		{"14", "14.1", ""},
		{"9007199254740993", "9007199254740992", limit + "9007199254740992 loosens 9007199254740993 (top)"}, // the same as a float
	} {
		_, problems := checkData(dataChain(baseline, "images: {min_age_days: "+c.above+"}\n", "images: {min_age_days: "+c.below+"}\n"))
		if c.want == "" {
			expect(t, problems)
		} else {
			expect(t, problems, c.want)
		}
		_, problems = checkData(dataChain("x.yaml", "l: ["+c.above+"]\n", "l: ["+c.below+"]\n"))
		if same := c.above == "14" && (c.below == "14.0" || c.below == "1.4e+1") || c.above == "14.0"; same {
			expect(t, problems)
		} else {
			expect(t, problems, "l: drops ")
		}
	}
}

func TestMergedNamesTheLayer(t *testing.T) {
	merged, problems := checkData(dataChain(baseline,
		"guarded: [a, 14]\nimages: {min_age_days: 14, max: 5}\nmode: strict\nempty: {}\n",
		"guarded: [b, 14, a, '14']\nimages: {min_age_days: 21, max: 5}\nnew: {k: [x, {y: z}]}\n",
		"guarded: [14, '14', c, b, a]\nimages: {min_age_days: 21}\nmode: strict\nempty: {later: 1}\n"))
	expect(t, problems)
	var lines []string
	var walk func(at string, v *Value)
	walk = func(at string, v *Value) {
		switch {
		case v.Map != nil:
			lines = append(lines, at+": mapping "+v.Layer)
			for _, k := range sortedKeys(v.Map) {
				walk(at+"."+k, v.Map[k])
			}
		case v.List != nil:
			lines = append(lines, at+": list "+v.Layer)
			for i, e := range v.List {
				walk(fmt.Sprintf("%s[%d]", at, i), e)
			}
		default:
			raw, err := json.Marshal(v.Scalar)
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, fmt.Sprintf("%s = %s %s", at, raw, v.Layer))
		}
	}
	walk("", merged[baseline])
	want := `: mapping top
.empty: mapping top
.empty.later = 1 low
.guarded: list top
.guarded[0] = "a" top
.guarded[1] = 14 top
.guarded[2] = "b" mid
.guarded[3] = "14" mid
.guarded[4] = "c" low
.images: mapping top
.images.max = 5 top
.images.min_age_days = 21 mid
.mode = "strict" top
.new: mapping mid
.new.k: list mid
.new.k[0] = "x" mid
.new.k[1]: mapping mid
.new.k[1].y = "z" mid`
	if got := strings.Join(lines, "\n"); got != want {
		t.Errorf("merged:\n%s\nwant:\n%s", got, want)
	}
}

// A list in a list in a list costs what its text costs, and not the text of each of them.
func TestDataNestedLists(t *testing.T) {
	const depth = 9990
	text := "a: " + strings.Repeat("[", depth) + strings.Repeat("]", depth) + "\n"
	data, err := schema.DecodeStrictYAML("x.yaml", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	v := own(data, "top", true)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 20<<20 {
		t.Errorf("%d bytes for a file of %d", used, len(text))
	}
	kept := 0
	var walk func(v *Value)
	walk = func(v *Value) {
		kept += len(v.text)
		for _, e := range v.List {
			walk(e)
		}
	}
	walk(v.Map["a"])
	if kept > len(text) {
		t.Errorf("keeps %d bytes of text for a file of %d", kept, len(text))
	}
	low := "a: [" + strings.Repeat("[", depth-1) + "1" + strings.Repeat("]", depth-1) + "]\n"
	_, problems := checkData(dataChain("x.yaml", text, low))
	expect(t, problems, "a: drops [[")
}

// A day without quotes is a moment for the strict reader, and is printed as the day.
func TestDataDays(t *testing.T) {
	const quoted = `"2026-12-25"`
	for _, c := range []struct{ above, below, want string }{
		{"a: 2026-12-25\n", "a: 2026-12-26\n", "low:standards/x.yaml: a: 2026-12-26 differs from 2026-12-25 (top)"},
		{"a: 2026-12-25\n", "a: " + quoted + "\n", `a: "2026-12-25" differs from "2026-12-25T00:00:00Z" (top)`},
		{"a: " + quoted + "\n", "a: 2026-12-25\n", `a: "2026-12-25T00:00:00Z" differs from "2026-12-25" (top)`},
		{"a: 2026-12-25T10:00:00Z\n", "a: 2026-12-25\n", "a: 2026-12-25 differs from 2026-12-25T10:00:00Z (top)"},
		{"a: 2026-12-25\n", "a: 2026-12-25\n", ""},
		{"a: 2026-12-25T00:00:00Zx\n", "a: x2026-12-25T00:00:00Z\n", "a: x2026-12-25T00:00:00Z differs from 2026-12-25T00:00:00Zx (top)"},
		{"l: [2026-12-25]\n", "l: [2026-12-26]\n", "l: drops 2026-12-25 from top"},
		{"l: [2026-12-25]\n", "l: [" + quoted + "]\n", `l: drops "2026-12-25T00:00:00Z" from top, and "2026-12-25" is another value`},
		{"l: ['14']\n", "l: [14]\n", `l: drops "14" from top, and 14 is another value`},
	} {
		_, problems := checkData(dataChain("x.yaml", c.above, c.below))
		if c.want == "" {
			expect(t, problems)
		} else if expect(t, problems, c.want); len(problems) == 1 && !strings.HasSuffix(problems[0].String(), c.want) {
			t.Errorf("have %s\nwant %s", problems[0], c.want)
		}
	}
	merged, _ := checkData(dataChain("x.yaml", "a: 2026-12-25\n", ""))
	if v := merged["x.yaml"].Map["a"]; v.Scalar != "2026-12-25T00:00:00Z" || v.String() != "2026-12-25" {
		t.Errorf("merged %v, printed %s", v.Scalar, v)
	}
}
