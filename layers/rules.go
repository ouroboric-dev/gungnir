package layers

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The forms of the company's script, check_standards.py. space is what its \s matches: more than Go's.
const (
	ruleID = `[A-Z]{2,}(?:-[A-Z]{2,})?-\d{2,}`
	space  = `[\s\v\x1c-\x1f\x{85}\p{Z}]`
)

var (
	strength      = map[string]int{"MUST": 3, "SHOULD": 2, "MAY": 1}
	findID        = regexp.MustCompile(ruleID)
	looksLikeRule = regexp.MustCompile(`^#{1,6}` + space + `+[A-Z]{2,}(-[A-Z0-9]+)+\b`)
	ruleHeading   = regexp.MustCompile(`^## (` + ruleID + `) \((MUST|SHOULD|MAY)\) (\S.*)$`)
	fenceLine     = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	tightensLine  = regexp.MustCompile(`^Tightens:` + space + `*(.*?)` + space + `*$`)
	tightensBody  = regexp.MustCompile(`^(none|` + ruleID + `(?: \([^)]*\))?(?:, ` + ruleID + `(?: \([^)]*\))?)*)$`)
	inBrackets    = regexp.MustCompile(` \([^)]*\)`)
	lineEnds      = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

// Rule is one rule heading of a layer.
type Rule struct {
	ID, Word, Title string // the word is MUST, SHOULD or MAY
	Tightens        []string
	Level           string // the repository that owns it
	Where           string // its file and line
}

// parseRules reads the rule headings of one level: "## <ID> (MUST|SHOULD|MAY) <title>", outside fenced blocks.
func parseRules(level Level) ([]Rule, []Problem) {
	var rules []Rule
	var problems []Problem
	for _, path := range level.Files.inStandards(markdown) {
		data := level.Files[path]
		if at := invalidUTF8(data); at >= 0 {
			problems = append(problems, Problem{Level: level.Name, Where: path, Message: fmt.Sprintf("cannot be read: not UTF-8 (byte %d)", at)})
			continue
		}
		lines := strings.Split(lineEnds.Replace(strings.TrimPrefix(string(data), "\ufeff")), "\n")
		fence := ""
		for i, line := range lines {
			m := ""
			if found := fenceLine.FindStringSubmatch(line); found != nil {
				m = found[1]
			}
			if fence != "" {
				if m != "" && m[0] == fence[0] && len(m) >= len(fence) && strings.TrimSpace(line) == m {
					fence = ""
				}
				continue
			}
			if m != "" {
				fence = m
				continue
			}
			if !looksLikeRule.MatchString(line) {
				continue
			}
			where := fmt.Sprintf("%s:%d", path, i+1)
			h := ruleHeading.FindStringSubmatch(line)
			if h == nil {
				problems = append(problems, Problem{Level: level.Name, Where: where,
					Message: fmt.Sprintf("rule heading does not parse: %q (want '## <ID> (MUST|SHOULD|MAY) <title>')", line)})
				continue
			}
			var tightens []string
			if j := nextContent(lines, i+1); j >= 0 {
				if t := tightensLine.FindStringSubmatch(lines[j]); t == nil {
				} else if !tightensBody.MatchString(t[1]) {
					problems = append(problems, Problem{Level: level.Name, Where: fmt.Sprintf("%s:%d", path, j+1),
						Message: fmt.Sprintf("Tightens line does not parse: %q (want 'Tightens: none' or 'Tightens: <ID>[ (<text>)], ...')", lines[j])})
				} else if t[1] != "none" {
					tightens = findID.FindAllString(inBrackets.ReplaceAllString(t[1], ""), -1)
				}
			}
			rules = append(rules, Rule{ID: h[1], Word: h[2], Title: h[3], Tightens: tightens, Level: level.Name, Where: where})
		}
	}
	return rules, problems
}

// invalidUTF8 is the place of the first byte that is not UTF-8, or -1.
func invalidUTF8(data []byte) int {
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			return i
		}
		i += size
	}
	return -1
}

func nextContent(lines []string, start int) int {
	for i := start; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "" {
			return i
		}
	}
	return -1
}

// checkRules checks the rules of a chain: an ID is there once, a prefix belongs to the highest level that uses it, and a
// rule tightens only rules of a level above, with a word that is no weaker. It returns the rules by ID.
func checkRules(chain []Level) (map[string]Rule, []Problem) {
	byID := map[string]Rule{}
	owner := map[string]int{} // prefix: the highest level that uses it; by its place, since two may have one name
	var problems []Problem
	for n, level := range chain {
		rules, found := parseRules(level)
		problems = append(problems, found...)
		add := func(r Rule, format string, args ...any) {
			problems = append(problems, Problem{Level: level.Name, Where: r.Where, Message: fmt.Sprintf(format, args...)})
		}
		var kept []Rule
		here := map[string]bool{} // the IDs that this level brings
		for _, r := range rules {
			if first, twice := byID[r.ID]; twice {
				add(r, "duplicate rule ID %s (also in %s:%s)", r.ID, first.Level, first.Where)
				continue
			}
			prefix, _, _ := strings.Cut(r.ID, "-")
			if first, used := owner[prefix]; !used {
				owner[prefix] = n
			} else if first != n {
				add(r, "prefix %s belongs to %s, not %s", prefix, chain[first].Name, level.Name)
			}
			byID[r.ID], here[r.ID] = r, true
			kept = append(kept, r)
		}
		for _, r := range kept {
			for _, t := range r.Tightens {
				if target, ok := byID[t]; !ok || here[t] {
					add(r, "%s tightens %s, which no level above defines", r.ID, t)
				} else if strength[r.Word] < strength[target.Word] {
					add(r, "%s is a %s but tightens %s, a %s", r.ID, r.Word, t, target.Word)
				}
			}
		}
	}
	return byID, problems
}
