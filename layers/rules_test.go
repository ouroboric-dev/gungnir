package layers

import (
	"strings"
	"testing"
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
