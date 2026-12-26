package layers

import (
	"bytes"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// level is a level in memory. The paths are relative to standards/.
func level(name string, files map[string]string) Level {
	l := Level{Name: name, Files: Files{}}
	for path, text := range files {
		l.Files["standards/"+path] = []byte(text)
	}
	return l
}

// expect asks for exactly as many problems as there are texts, each text in one of its own, in order.
func expect(t *testing.T, problems []Problem, texts ...string) {
	t.Helper()
	problems = withoutPins(slices.Clone(problems))
	bad := len(problems) != len(texts)
	for i := 0; !bad && i < len(texts); i++ {
		bad = !strings.Contains(problems[i].String(), texts[i]) || problems[i].Warning
	}
	if !bad {
		return
	}
	t.Errorf("%d problems, want %d", len(problems), len(texts))
	for _, p := range problems {
		t.Logf("  have %s", p)
	}
	for _, w := range texts {
		t.Logf("  want %s", w)
	}
}

func readLevel(t *testing.T, dir, name string) Level {
	t.Helper()
	l, err := readTree(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestRules holds the eleven cases of rules of the company's script (check-standards.test.sh), under its names, and
// then those of its own.
func TestRules(t *testing.T) {
	const must = "## OU-AA-01 (MUST) x\n"
	type files = map[string]string
	for _, c := range []struct {
		name     string
		top, low files
		want     []string
	}{
		{"rules ok", files{"a.md": "# A\n\n## OU-AA-01 (MUST) x\nTightens: none\n\nbody\n\n## RR-01 (SHOULD) y\n\nbody\n"}, files{"b.md": "# B\n"}, nil},
		{"headings in fences are not rules", files{"a.md": "```md\n## OU-AA-01 (MUST) x\n## OU-AA-09 MUST bad\n```\n\n~~~\n## OU-AA-01 (MUST) x\n~~~\n\n## OU-AA-01 (MUST) real\n"}, files{"b.md": "# B\n"}, nil},
		{"bad headings", files{"a.md": "## OU-AA-02 MUST x\n\n### OU-AA-03 (MUST) x\n\n## OU-AA-04 (MUSTN'T) x\n"}, files{"b.md": "# B\n"}, []string{
			"top:standards/a.md:1: rule heading does not parse", "top:standards/a.md:3: rule heading does not parse", "top:standards/a.md:5: rule heading does not parse"}},
		{"duplicate ID", files{"a.md": must}, files{"b.md": "## OU-AA-01 (MUST) y\n"}, []string{
			"low:standards/b.md:1: duplicate rule ID OU-AA-01 (also in top:standards/a.md:1)"}},
		{"prefix of a higher level", files{"a.md": must}, files{"b.md": "## OU-BB-01 (MUST) y\n"}, []string{
			"low:standards/b.md:1: prefix OU belongs to top, not low"}},
		{"tightens unknown target", files{"a.md": must + "Tightens: none\n"}, files{"b.md": "## YG-AA-01 (MUST) z\nTightens: OU-ZZ-09\n"}, []string{
			"low:standards/b.md:1: YG-AA-01 tightens OU-ZZ-09, which no level above defines"}},
		{"tightens unknown target, one of the same level", files{"a.md": must + "Tightens: none\n\n## OU-AA-02 (MUST) y\nTightens: OU-AA-01\n"}, files{"b.md": "# B\n"}, []string{
			"top:standards/a.md:4: OU-AA-02 tightens OU-AA-01, which no level above defines"}},
		{"tightens with a weaker word", files{"a.md": must}, files{"b.md": "## YG-AA-01 (SHOULD) y\nTightens: OU-AA-01 (more)\n"}, []string{
			"YG-AA-01 is a SHOULD but tightens OU-AA-01, a MUST"}},
		{"tightens syntax", files{"a.md": must}, files{"b.md": "## YG-AA-01 (MUST) y\nTightens: OU-AA-01 and more\n"}, []string{
			"low:standards/b.md:2: Tightens line does not parse"}},
		{"tightens ok", files{"a.md": "## OU-AA-01 (SHOULD) x\n\n## OU-AA-02 (MUST) x\n"}, files{"b.md": "## YG-AA-01 (MUST) y\n\nTightens: OU-AA-01 (why, here), OU-AA-02\n"}, nil},

		{"a longer fence holds a shorter one", files{"a.md": "````md\n```\n## OU-AA-01 (MUST) x\n```\n~~~~\n## OU-AA-01 (MUST) x\n```` no end\n## OU-AA-01 (MUST) x\n````\n" + must}, nil, nil},
		{"a wide space, a byte order mark, other line ends", files{"a.md": "\ufeff## OU-AA-01 MUST x\r\n##\u00a0OU-AA-02 (MUST) x\r\r\n## OU-AA-03 (MUST) x"}, nil, []string{
			"a.md:1: rule heading does not parse", "a.md:2: rule heading does not parse"}},
		{"the first of two files has the ID", files{"a/z.md": must, "a-b.md": must}, nil, []string{
			"top:standards/a-b.md:1: duplicate rule ID OU-AA-01 (also in top:standards/a/z.md:1)"}},
		{"only standards/**/*.md", files{"a.markdown": must, "a.yaml": must, "a.md": must}, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, problems := checkRules([]Level{level("top", c.top), level("low", c.low)})
			expect(t, problems, c.want...)
		})
	}
	t.Run("submodule skipped", func(t *testing.T) {
		top := t.TempDir()
		write(t, top, "standards/a.md", must)
		write(t, top, "standards/mimir/r.md", "## OU-AA-01 (MUST) dup\n## bad AA-1\n## OU-ZZ-01 MUST x\n")
		write(t, top, "standards/mimir/.git", "gitdir: ../../.git/modules/mimir\n")
		chain := []Level{readLevel(t, top, "top"), level("low", files{"b.md": "# B\n"})}
		rules, problems := checkRules(chain)
		expect(t, append(problems, checkOdd(chain)...))
		if len(rules) != 1 {
			t.Errorf("rules = %v", rules)
		}
	})
	t.Run("real tree", func(t *testing.T) {
		chain := []Level{readLevel(t, "testdata/real/ouroboric", "ouroboric")}
		rules, problems := checkRules(chain)
		expect(t, append(problems, checkOdd(chain)...))
		if r := rules["OU-HV-02"]; r.Word != "MUST" || r.Level != "ouroboric" || !strings.HasPrefix(r.Where, "standards/hvergelmir/README.md:") {
			t.Errorf("OU-HV-02 = %+v", r)
		}
	})
	t.Run("a repository of the same name has not the prefix", func(t *testing.T) {
		_, problems := checkRules([]Level{level("x", files{"a.md": must}), level("x", files{"b.md": "## OU-BB-01 (MUST) y\n"})})
		expect(t, problems, "prefix OU belongs to x")
	})
	rules, _ := checkRules([]Level{level("top", files{"a.md": must}), level("low", files{"b.md": "\n## YG-AA-01 (MUST) y z\n\nTightens: OU-AA-01 (why)\n"})})
	if r := rules["YG-AA-01"]; r.ID != "YG-AA-01" || r.Word != "MUST" || r.Title != "y z" || strings.Join(r.Tightens, " ") != "OU-AA-01" || r.Level != "low" || r.Where != "standards/b.md:2" {
		t.Errorf("YG-AA-01 = %+v", r)
	}
}

// A heading that a reader sees as a rule is a rule or a problem, and never nothing. The script passes most of these in
// silence.
func TestAHeadingThatOnlyLooksLikeARule(t *testing.T) {
	const parse = "rule heading does not parse"
	for name, text := range map[string]string{
		"a space before":              " ## OU-AA-01 (MUST) x",
		"three spaces before":         "   ## OU-AA-01 (MUST) x",
		"bold":                        "## **OU-AA-01** (MUST) x",
		"underlined":                  "## __OU-AA-01__ (MUST) x",
		"code":                        "## `OU-AA-01` (MUST) x",
		"a link":                      "## [OU-AA-01](https://x/y) (MUST) x",
		"a link at its end":           "## OU-1[x](https://x/y) (MUST) x",
		"half a link":                 "## [OU](u)-AA-01 (MUST) x",
		"a zero-width space":          "## O\u200bU-AA-01 (MUST) x",
		"a soft hyphen":               "## OU\u00ad-AA-01 (MUST) x",
		"another hyphen":              "## OU\u2011AA\u201001 (MUST) x",
		"a minus":                     "## OU\u2212AA\u221201 (MUST) x",
		"full width":                  "## \uff2f\uff35\uff0dAA-01 (MUST) x",
		"Cyrillic":                    "## \u041eU-\u0410\u0410-01 (MUST) x",
		"Greek":                       "## \u039fU-\u0391\u0391-01 (MUST) x",
		"an accent":                   "## O\u0301U-AA-01 (MUST) x",
		"Arabic digits":               "## OU-AA-\u0660\u0661 (MUST) x",
		"lower case":                  "## ou-aa-01 (must) x",
		"lower case, two parts":       "## rr-13 (must) x",
		"an entity":                   "## OU&#45;AA&hyphen;01 (MUST) x",
		"an escape":                   "## OU\\-AA\\-01 (MUST) x",
		"a comment":                   "## <!-- x -->OU-<!-- y -->AA-01 (MUST) x",
		"a tag":                       "## <b>OU</b>-AA-01 (MUST) x",
		"quotes":                      "## \u201cOU-AA-01\u201d (MUST) x",
		"a tab":                       "##\tOU-AA-01 (MUST) x",
		"underlined with =":           "OU-AA-01 (MUST) x\n===",
		"underlined with -":           "OU-AA-01 (MUST)\nx\n  ---",
		"in a quote":                  "> ## OU-AA-01 (MUST) x",
		"in a quote, underlined":      "> OU-AA-01 (MUST) x\n> ---",
		"in a list item":              "- ## OU-AA-01 (MUST) x",
		"in a numbered item":          "12. ## OU-AA-01 (MUST) x",
		"below a list item":           "- a\n\n    ## OU-AA-01 (MUST) x",
		"in an item in an item":       "1. a\n   - b\n\n     ## OU-AA-01 (MUST) x",
		"in a quote in an item":       "- > ## OU-AA-01 (MUST) x",
		"after a lazy line":           "- a\nb\n    \n    ## OU-AA-01 (MUST) x",
		"after an empty item":         "-\n\n  OU-AA-01 (MUST) x\n---",
		"a paragraph, a backslash":    "\\\nOU-AA-01 x\n---",
		"a paragraph, an entity":      "&nbsp;\nOU-AA-01 x\n---",
		"a paragraph, nothing shown":  "\u200b\nOU-AA-01 x\n---",
		"a paragraph, an empty link":  "[](x)\nOU-AA-01 x\n---",
		"a paragraph, empty tags":     "<b></b>\nOU-AA-01 x\n---",
		"a paragraph, a comment":      "a<!--\n-->\nb (MAY) x\n---",
		"a paragraph, a definition":   "[a]: b\n[c]: <d> 'e'\nOU-AA-01 x\n---",
		"a paragraph in a quote":      "> \\\n> OU-AA-01 x\n> ---",
		"a number before":             "## 1. OU-AA-01 (MAY) x",
		"a word before":               "## Rule OU-AA-01 (MAY) x",
		"underscores in it":           "## OU_AA_01 (MAY) x",
		"a zero for an O":             "## 0U-AA-01 (MAY) x",
		"in angle brackets":           "## <OU-AA-01> (MAY) x",
		"in angle brackets, code":     "## `<OU-AA-01>` (MAY) x",
		"a word in small letters":     "### 1. OU-AA-01 (**should**) x",
		"a word in a tag":             "## <OU-AA-01 (MAY)> x",
		"an item after an HTML item":  "* <div>\n* ## OU-AA-01 (MAY) x",
		"an item after a comment":     "<!-- a -->\n1. ## OU-AA-01 (MAY) x",
		"an item after code":          "\t<!X\n\t\n1. ## OU-AA-01 (MAY) x",
		"underlined, a space after":   "OU-AA-01 (MAY) x\n- ",
		"after <?":                    "<?\n\n```\n?>\n## OU-AA-1 (MUST) x",
		"after CDATA":                 "<![CDATA[\n\n```\n>\n]]>\n## OU-AA-1 (MUST) x",
		"after <!X":                   "<!X\n\n```\n>\n## OU-AA-1 (MUST) x",
		"after style":                 "<style>\n\n```\n</style>\n## OU-AA-1 (MUST) x",
		"a circle around":             "## O\u20ddU-AA-01 x",
		"a filler that does not show": "## O\u3164U-AA-01 x",
		"in HTML":                     "<h2>OU-AA-01 (MUST) x</h2>",
		"after no fence":              "``` a`b\n## OU-AA-1 (MUST) x",
		"after a fence in an item":    "- ```\n  a\n  ```\n\n## OU-AA-1 (MUST) x\n\n- ```\n  a\n  ```",
		"after a comment":             "<!--\n```\n-->\n\n## OU-AA-1 (MUST) x\n\n<!--\n```\n-->",
		"after a comment on a line":   "<!-- a -->\n## OU-AA-1 (MUST) x",
		"after pre":                   "<pre>\n\n~~~\n</pre>\n## OU-AA-1 (MUST) x\n<PRE>\n~~~\n</PRE>",
		"after a div":                 "<div>\n```\n\n## OU-AA-1 (MUST) x\n\n<div>\n```\n",
		"after a tag on its line":     "<x-y a=\"b\">\n```\n\n## OU-AA-1 (MUST) x\n\n</x-y>\n```\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, problems := checkRules([]Level{level("top", map[string]string{"a.md": text + "\n"})})
			expect(t, problems, parse)
		})
	}
	// What no reader takes for a rule heading.
	for name, text := range map[string]string{
		"a word with a hyphen":        "## One-way in\n## Read-only\n### Spec-driven work\n## The rule OU-AA-01\n## PR-friendly\n## step-1",
		"code by its indentation":     "a\n\n    ## OU-AA-1 (MUST) x",
		"code, then a ruler":          "    OU-AA-01 (MUST) x\n---",
		"code in a list item":         "- a\n\n      ## OU-AA-1 (MUST) x",
		"a fence in a list item":      "- ```md\n  ## OU-AA-1 (MUST) x\n  ```\n1. a\n\n   ~~~\n   ## OU-AA-1 (MUST) x\n   ~~~",
		"a fence in a quote":          "> ```md\n> ## OU-AA-1 (MUST) x\n> ```",
		"a shorter end, a text at it": "````\n```\n## OU-AA-1 (MUST) x\n```` a\n## OU-AA-1 (MUST) x\n    ````\n## OU-AA-1 (MUST) x\n````",
		"no list in a paragraph":      "a\n2. ## OU-AA-1 (MUST) x",
		"a tag in a paragraph":        "a\n<x>\n```\n## OU-AA-1 (MUST) x\n```",
		"a line in a paragraph":       "a\nOU-AA-01 (MUST) x\n\n---\n\nOU-AA-01 is a rule.",
		"no space after #":            "#OU-AA-01 (MUST) x",
		"a table":                     "OU-AA-01 | x\n--- | ---\n",
		"breaks and front matter":     "---\ntitle: x\n---\n\n* * *\n\n- - -\n",
	} {
		t.Run("no heading: "+name, func(t *testing.T) {
			_, problems := checkRules([]Level{level("top", map[string]string{"a.md": text + "\n"})})
			expect(t, problems)
		})
	}
	for name, c := range map[string]struct{ text, want string }{
		"at the end":          {"a\n\n```sh\n## OU-AA-01 (MUST) x\n", "top:standards/a.md:3: this fenced block has no end, so what follows is not read"},
		"at the end, a quote": {"> ~~~\n> a", "a.md:1: this fenced block has no end"},
		"with its list item":  {"- ```\n  a\n\n## OU-AA-01 (MUST) x", "a.md:1: this fenced block has no end"},
		"too deep":            {strings.Repeat("> ", 101) + "a", "a.md:1: more than 100 lists and quotes in one another"},
	} {
		t.Run("a fence with no end, or no bottom: "+name, func(t *testing.T) {
			_, problems := checkRules([]Level{level("top", map[string]string{"a.md": c.text + "\n"})})
			expect(t, problems, c.want)
		})
	}
}

// Small letters start an ID only when a rule of the chain has the prefix.
func TestAHeadingInSmallLetters(t *testing.T) {
	const words = "## sha-256\n## utf-16\n## Phase-10\n## us-east-1\n"
	rule := level("low", map[string]string{"b.md": "## OU-AA-01 (MUST) x\n"})
	_, problems := checkRules([]Level{level("top", map[string]string{"a.md": words + "## ou-aa-01 x\n## Rr-13 x\n"}), rule})
	expect(t, problems, `top:standards/a.md:5: rule heading does not parse: "## ou-aa-01 x" (want '## <ID> (MUST|SHOULD|MAY) <title>', or start the heading with another word)`)
	_, problems = checkRules([]Level{level("top", map[string]string{"a.md": words + "## ou-aa-01 x\n"})})
	expect(t, problems)
	_, problems = checkRules([]Level{level("top", map[string]string{"a.md": "## SHA-256\n## What you (may) do\n"})})
	expect(t, problems, "or start the heading with another word)", `"## What you (may) do" (want '## <ID> (MUST|SHOULD|MAY) <title>', or a heading with no (MUST), (SHOULD) or (MAY) in it)`)
}

// The heading of a paragraph costs what its text costs: four times the lines take four times the memory, and not
// sixteen. No fixed limit would do, since the race detector makes regexp allocate more.
func TestALongParagraph(t *testing.T) {
	used := func(lines int) uint64 {
		chain := []Level{level("top", map[string]string{"a.md": strings.Repeat("a\n", lines) + "---\n"})}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		checkRules(chain)
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	if short, long := used(1<<13), used(1<<15); long > 8*short {
		t.Errorf("%d bytes, and %d for four times the lines", short, long)
	}
}

func TestATightensLineOutOfItsPlace(t *testing.T) {
	const top, want = "## OU-AA-01 (MUST) x\n", "low:standards/b.md:3: a Tightens line stands right under its rule heading, in the form 'Tightens: none' or 'Tightens: <ID>[ (<text>)], ...'"
	for name, text := range map[string]string{
		"indented":                           "\n  Tightens: OU-AA-01",
		"indented as code":                   "\n    Tightens: OU-AA-01",
		"bold":                               "\n**Tightens:** OU-AA-01",
		"lower case":                         "\ntightens: OU-AA-01",
		"a space before the colon":           "\nTightens : OU-AA-01",
		"another colon":                      "\nTightens\uff1a OU-AA-01",
		"after a line that only looks empty": "\u200b\nTightens: OU-AA-01",
		"after a text":                       "a\nTightens: OU-AA-01",
		"in a list":                          "\n- Tightens: OU-AA-01",
		"as a heading":                       "\n## Tightens: OU-AA-01",
		"underlined, below a ruler":          "***\nTightens: OU-AA-01\n---",
		"as a heading below":                 "\n### Tightens: OU-AA-01",
		"underlined":                         "\nTightens: OU-AA-01\n---",
		"in a quote":                         "\n> Tightens: OU-AA-01",
		"twice":                              "Tightens: OU-AA-01\nTightens: OU-AA-01",
	} {
		t.Run(name, func(t *testing.T) {
			_, problems := checkRules([]Level{level("top", map[string]string{"a.md": top}), level("low", map[string]string{"b.md": "## YG-AA-01 (MUST) y\n" + text + "\n"})})
			expect(t, problems, want)
		})
	}
	// A line under link definitions alone makes no heading, so the rule goes on.
	_, problems := checkRules([]Level{level("low", map[string]string{"b.md": top + "\n[a]: b\n---\n**Tightens:** none\n"})})
	expect(t, problems, "low:standards/b.md:5: a Tightens line stands right under")
	for name, text := range map[string]string{
		"after lines with nothing but spaces": "## YG-AA-01 (MUST) y\n \u00a0\t\n\x1c\nTightens: OU-AA-01\n",
		"no line of it":                       "# How\n\n**Tightens:** names rules.\n\n## YG-AA-01 (MUST) y\n\nIt tightens: a.\n\n```\nTightens: x\n```\n\n## More\n\nTightens: a word\n",
	} {
		t.Run(name, func(t *testing.T) {
			rules, problems := checkRules([]Level{level("top", map[string]string{"a.md": top}), level("low", map[string]string{"b.md": text})})
			expect(t, problems)
			if rules["YG-AA-01"].ID == "" {
				t.Error("no rule")
			}
		})
	}
}

// The text of a layer stands in the messages. It starts no line, where GitHub would take ::error:: as a command, and
// sends nothing to a terminal.
func TestAProblemIsOneLine(t *testing.T) {
	const nasty = "a\n::error::b\r\x1b[31m\u202e\u2028\x7f"
	quoted, err := json.Marshal(nasty)
	if err != nil {
		t.Fatal(err)
	}
	quoted = bytes.ReplaceAll(quoted, []byte("\x7f"), []byte(`\u007f`)) // YAML refuses the character itself
	low := level("low", map[string]string{"x.yaml": string(quoted) + ": [2]\n", nasty + ".md": "## OU-AA-01\x1b[31m\u202e x\n"})
	low.Odd = []Odd{{Path: "standards/" + nasty, What: Link}}
	problems := problemsOf(level("top", map[string]string{"x.yaml": string(quoted) + ": [" + string(quoted) + "]\n"}), low)
	expect(t, problems, `low:standards/a\u000a::error::b\u000d\u001b[31m\u202e\u2028\u007f: is a symbolic link`, "rule heading does not parse", `x.yaml: a\u000a::error::b\u000d\u001b[31m\u202e\u2028\u007f: drops a\u000a::error::b`)
	for _, p := range append(problems, Problem{Level: "l", Where: "w\xff", Message: "\t"}) {
		if s := p.String(); strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) || !utf8.ValidString(s) {
			t.Errorf("%q", s)
		}
	}
}
