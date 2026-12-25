package layers

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	exceptionsFile = "low:standards/urd/exceptions.yaml: "
	record         = "- id: EX-2026-001\n  rule: RR-13\n  scope: [helheim-go, odin, gleipnir]\n  what: w\n  why: y\n  approved_by: founder\n  date: 2026-12-11\n  expires: 2026-12-22\n"
)

// changed is the record with one text in place of another.
func changed(t *testing.T, from, to string) string {
	t.Helper()
	if !strings.Contains(record, from) {
		t.Fatalf("the record holds no %q", from)
	}
	return strings.Replace(record, from, to, 1)
}

// exceptionChain is the chain of the script's cases: top and low, each with a rule, and the records of each.
func exceptionChain(top, low string) []Level {
	return []Level{
		level("top", map[string]string{"a.md": "## OU-AA-01 (MUST) x\n", exceptions: top}),
		level("low", map[string]string{"a.md": "## RR-13 (MUST) x\n", exceptions: low}),
	}
}

// inTree is a tree with helheim-go, odin and gleipnir below each layer, and voluspa below the first too.
func inTree(holder int, names []string) (map[string]bool, map[string]string, few) {
	found := map[string]bool{"helheim-go": true, "odin": true, "gleipnir": true, "voluspa": holder == 0}
	return found, nil, few{}
}

func noon(day string) time.Time {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return d.Add(12 * time.Hour)
}

// exceptionsOf checks a chain in which no scope is in doubt.
func exceptionsOf(t *testing.T, chain []Level, checked int, now time.Time) []Problem {
	t.Helper()
	rules, _ := checkRules(chain)
	problems, err := checkExceptions(chain, rules, checked, inTree, now)
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

// TestExceptions holds the cases of exceptions of the company's script (check-standards.test.sh), under its names, and
// then those of its own. The script's cases of expiry are in TestWhoAnExpiryStops.
func TestExceptions(t *testing.T) {
	const first = exceptionsFile + "EX-2026-001: "
	for _, c := range []struct {
		name, top, low string
		want           []string
	}{
		{"exceptions ok", "", record, nil},
		{"missing field", "", changed(t, "  why: y\n", ""), []string{first + "missing field why"}},
		{"bad ID", "", changed(t, "EX-2026-001", "EX-26-1"), []string{exceptionsFile + "EX-26-1: the ID is not EX-YYYY-NNN"}},
		{"duplicate ID", changed(t, "RR-13", "OU-AA-01"), record, []string{first + "duplicate exception ID"}},
		{"a rule of a higher level", "", changed(t, "RR-13", "OU-AA-01"), []string{first + "rule OU-AA-01 is not a rule of low"}},
		{"scope typo", "", changed(t, "odin,", "odinn,"), []string{first + "scope odinn is not a repo below low"}},
		{"* mixed", "", changed(t, "[helheim-go, odin, gleipnir]", `["*", odin]`), []string{first + "scope mixes * with names"}},
		{"* alone", "", changed(t, "[helheim-go, odin, gleipnir]", `["*"]`), nil},
		{"expires before its date", "", changed(t, "expires: 2026-12-22", "expires: 2026-12-10"), []string{first + "expires before its date"}},
		{"expires is no day", "", changed(t, "expires: 2026-12-22", "expires: soon"), []string{first + "expires is not YYYY-MM-DD"}},
		{"no list", "", "not: a list\n", []string{exceptionsFile + "is not a list of exceptions"}},
		{"no mapping", "", "- just a string\n", []string{exceptionsFile + "#1: is not a mapping"}},
		{"does not parse", "", "- [a\n", []string{exceptionsFile + "does not parse: "}},

		{"no records", "[]\n", "# none\n", nil},
		{"nothing in it", "", "- {}\n", []string{"#1: missing field id", "#1: missing field rule", "#1: missing field scope", "#1: missing field what",
			"#1: missing field why", "#1: missing field approved_by", "#1: missing field date", "#1: missing field expires"}},
		{"empty fields", "", `- {id: "", rule: "", scope: [], what: "", why: ~, approved_by: [], date: "", expires: }` + "\n", []string{
			"#1: missing field id", "#1: missing field rule", "#1: missing field scope", "#1: what says nothing",
			"#1: missing field why", "#1: approved_by is not text", "#1: missing field date", "#1: missing field expires"}},
		{"a text that shows nothing", "", changed(t, "what: w", `what: " \u00a0\u200b\u3164\u0301\t"`), []string{first + "what says nothing"}},
		{"a text of one letter and a mark", "", changed(t, "what: w", `what: " e\u0301"`), nil},
		{"no text", "", changed(t, "approved_by: founder", "approved_by: 5"), []string{first + "approved_by is not text"}},
		{"no text, a list", "", changed(t, "why: y", "why: [y]"), []string{first + "why is not text"}},
		{"an unknown field", "", changed(t, "  why: y\n", "  why: y\n  expire: 2027-12-22\n  Rule: x\n"), []string{first + "unknown field Rule", first + "unknown field expire"}},
		{"values of another kind", "", "- {id: 1, rule: [RR-13], scope: odin, what: w, why: y, approved_by: f, date: [2026-12-11], expires: {a: 1}}\n", []string{
			"#1: the ID is not EX-YYYY-NNN", `#1: rule ["RR-13"] is not a rule of low`, "#1: scope is not a list of repo names",
			"#1: date is not YYYY-MM-DD", "#1: expires is not YYYY-MM-DD"}},
		{"a scope with a number", "", changed(t, "odin,", "14,"), []string{first + "scope is not a list of repo names"}},
		{"a rule that is nowhere", "", changed(t, "RR-13", "RR-14"), []string{first + "rule RR-14 is not a rule of low"}},
		{"twice in one file", "", record + record, []string{first + "duplicate exception ID"}},
		{"the other records are checked", "", "- a\n" + changed(t, "  why: y\n", ""), []string{"#1: is not a mapping", first + "missing field why"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			expect(t, exceptionsOf(t, exceptionChain(c.top, c.low), 1, noon("2026-12-12")), c.want...)
		})
	}
	t.Run("the real file", func(t *testing.T) {
		chain := []Level{readLevel(t, "testdata/real/ouroboric", "ouroboric")}
		expect(t, exceptionsOf(t, chain, 0, noon("2026-12-12")))
		if len(exceptionsOf(t, chain, 0, noon("2027-06-13"))) != 1 {
			t.Error("the file was not read")
		}
	})
	t.Run("a folder in its place", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "standards/urd/exceptions.yaml/x", "")
		chain := []Level{readLevel(t, dir, "low")}
		expect(t, append(checkOdd(chain), exceptionsOf(t, chain, 0, noon("2026-12-12"))...), exceptionsFile+"is a folder")
	})
}

func TestExceptionDays(t *testing.T) {
	const expired = "EX-2026-001: expired after 2026-12-22"
	lastSecond := noon("2026-12-23").Add(-12*time.Hour - time.Second)
	for _, day := range []string{"2026-12-22", `"2026-12-22"`, "'2026-12-22'"} {
		chain := exceptionChain("", changed(t, "2026-12-22", day))
		expect(t, exceptionsOf(t, chain, 1, lastSecond))
		problems := exceptionsOf(t, chain, 1, lastSecond.Add(time.Second))
		expect(t, problems, exceptionsFile+expired)
		if len(problems) == 1 && problems[0].Message != expired {
			t.Errorf("%s: message %q", day, problems[0].Message)
		}
		// The day is that of UTC, wherever the machine stands.
		expect(t, exceptionsOf(t, chain, 1, lastSecond.In(time.FixedZone("east", 14*3600))))
		expect(t, exceptionsOf(t, chain, 1, lastSecond.Add(time.Second).In(time.FixedZone("west", -11*3600))), expired)
	}
	for _, day := range []string{"2026-12-22T00:00:00Z", `"2026-12-22T00:00:00Z"`, "2026-12-22 00:00:00", "2026-12-32", "2026-02-29", "2026-12-9", "20261222", `" 2026-12-22"`, "true"} {
		expect(t, exceptionsOf(t, exceptionChain("", changed(t, "2026-12-22", day)), 1, noon("2026-12-12")), "expires is not YYYY-MM-DD")
	}
	expect(t, exceptionsOf(t, exceptionChain("", changed(t, "2026-12-11", "2026-12-11T00:00:00Z")), 1, noon("2026-12-12")), "date is not YYYY-MM-DD")
	expect(t, exceptionsOf(t, exceptionChain("", changed(t, "2026-12-11", "2026-12-22")), 1, noon("2026-12-22")))
	expect(t, exceptionsOf(t, exceptionChain("", changed(t, "  expires:", "  \"expires\":")), 1, noon("2026-12-23")), expired)
}

func TestWhoAnExpiryStops(t *testing.T) {
	const expired = exceptionsFile + "EX-2026-001: expired after 2026-12-22"
	const warning = exceptionsFile + "warning: EX-2026-001: expired after 2026-12-22"
	leaf := func(name string) []Level { return append(exceptionChain("", record), level(name, nil)) }
	everyone := append(exceptionChain("", changed(t, "[helheim-go, odin, gleipnir]", `["*"]`)), level("voluspa", nil))
	for _, c := range []struct {
		name    string
		chain   []Level
		checked int
		want    string
	}{
		{"expired, the owner's error", exceptionChain("", record), 1, expired},
		{"expired, a repo's warning", leaf("odin"), 2, warning},
		{"a repository outside the scope", leaf("voluspa"), 2, ""},
		{"* covers each one", everyone, 2, warning},
		{"a layer above checks the holder", exceptionChain("", record), 0, warning},
		{"a layer of the holder's name", leaf("low"), 2, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			expect(t, exceptionsOf(t, c.chain, c.checked, noon("2026-12-22")))
			problems := exceptionsOf(t, c.chain, c.checked, noon("2026-12-23"))
			if c.want == "" {
				expect(t, problems)
			} else if len(problems) != 1 || problems[0].String() != c.want || problems[0].Warning != (c.want == warning) {
				t.Errorf("have %v, want %s", problems, c.want)
			}
		})
	}
}

func TestScope(t *testing.T) {
	const today = "2026-12-12"
	typo := changed(t, "odin,", "odinn,")
	expect(t, exceptionsOf(t, exceptionChain("", typo), 1, noon(today)), exceptionsFile+"EX-2026-001: scope odinn is not a repo below low")
	above := exceptionChain(strings.Replace(typo, "RR-13", "OU-AA-01", 1), "")
	expect(t, exceptionsOf(t, above, 1, noon(today)), "top:standards/urd/exceptions.yaml: EX-2026-001: scope odinn is not a repo below top")

	run := func(chain []Level, below below) ([]Problem, error) {
		rules, _ := checkRules(chain)
		return checkExceptions(chain, rules, 1, below, noon(today))
	}
	star := changed(t, "[helheim-go, odin, gleipnir]", `["*"]`)
	problems, err := run(exceptionChain(strings.NewReplacer("RR-13", "OU-AA-01", "-001", "-002").Replace(star), star), func(int, []string) (map[string]bool, map[string]string, few) {
		t.Error("asked for the names below a layer whose scopes are all *")
		return nil, nil, few{}
	})
	expect(t, problems)
	if err != nil {
		t.Error(err)
	}

	// It is asked once for each layer, for all of its names.
	var asked []string
	second := strings.NewReplacer("-001", "-002", "helheim-go", "voluspa").Replace(record)
	problems, err = run(exceptionChain("", record+second), func(holder int, names []string) (map[string]bool, map[string]string, few) {
		asked = append(asked, string(rune('0'+holder))+" "+strings.Join(names, " "))
		return map[string]bool{"odin": true, "helheim-go": true, "voluspa": true, "gleipnir": true}, nil, few{[]string{"org/private"}, 1}
	})
	expect(t, problems)
	if err != nil || !slices.Equal(asked, []string{"1 gleipnir helheim-go odin voluspa"}) {
		t.Errorf("asked %q, error %v", asked, err)
	}

	// A name that is not found is in doubt when a repository could not be read. The rest is still reported.
	problems, err = run(exceptionChain("", typo+strings.Replace(second, "  why: y\n", "", 1)), func(int, []string) (map[string]bool, map[string]string, few) {
		return map[string]bool{"odin": true, "helheim-go": true, "gleipnir": true}, nil, few{[]string{"org/private", "org/gone"}, 2}
	})
	expect(t, problems, "EX-2026-002: missing field why")
	want := "low: EX-2026-001: cannot check the scope: odinn was not found, and these repositories below low could not be read: org/private, org/gone\n" +
		"low: EX-2026-002: cannot check the scope: voluspa was not found, and these repositories below low could not be read: org/private, org/gone"
	if err == nil || err.Error() != want {
		t.Errorf("error %v\nwant %s", err, want)
	}
}

// The error carries text of a layer and of a host, as a problem does.
func TestTheErrorOfAScopeIsOneLine(t *testing.T) {
	const nasty, shown = "a\n::error::b\x1b[31m", `a\u000a::error::b\u001b[31m`
	quoted := `"a\n::error::b\e[31m"`
	text := strings.NewReplacer("EX-2026-001", quoted, "helheim-go, odin, gleipnir", quoted+", zz").Replace(record)
	chain := exceptionChain("", text)
	rules, _ := checkRules(chain)
	_, err := checkExceptions(chain, rules, 1, func(int, []string) (map[string]bool, map[string]string, few) {
		return nil, nil, few{[]string{nasty, "org/x"}, 2}
	}, noon("2026-12-12"))
	line := "low: " + shown + ": cannot check the scope: " + shown + ", zz were not found, and these repositories below low could not be read: " + shown + ", org/x"
	if err == nil || err.Error() != line {
		t.Errorf("error %v\nwant  %s", err, line)
	}
}

func TestTwoLayersWithOneName(t *testing.T) {
	chain := exceptionChain("", changed(t, "RR-13", "OU-AA-01"))
	chain[0].Name = "low"
	expect(t, exceptionsOf(t, chain, 1, noon("2026-12-12")), "EX-2026-001: rule OU-AA-01 is not a rule of low")
	chain = exceptionChain(changed(t, "RR-13", "OU-AA-01"), "")
	chain[0].Name = "low"
	expect(t, exceptionsOf(t, chain, 1, noon("2026-12-23"))) // the record is of the other one, and does not cover this one
	star := strings.NewReplacer("RR-13", "OU-AA-01", "[helheim-go, odin, gleipnir]", `["*"]`).Replace(record)
	chain = exceptionChain(star, "")
	chain[0].Name = "low"
	if problems := exceptionsOf(t, chain, 1, noon("2026-12-23")); len(problems) != 1 || !problems[0].Warning {
		t.Errorf("have %v, want one warning", problems)
	}
}
