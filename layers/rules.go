package layers

import (
	"fmt"
	"regexp"
	"slices"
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
	startsLikeID  = regexp.MustCompile(`^[A-Z]{2,}(?:-[A-Z0-9]+)+\b`)        // of a line that fold returns
	startsWithID  = regexp.MustCompile(`^[A-Z]{2,}(?:-[A-Z]{2,}-\d|-\d{2})`) // the same in capitals: "Read-only" is none
	likeTightens  = regexp.MustCompile(`^TIGHTENS` + space + `*:`)           // the same
	ruleHeading   = regexp.MustCompile(`^## (` + ruleID + `) \((MUST|SHOULD|MAY)\) (\S.*)$`)
	tightensLine  = regexp.MustCompile(`^Tightens:` + space + `*(.*?)` + space + `*$`)
	tightensBody  = regexp.MustCompile(`^(none|` + ruleID + `(?: \([^)]*\))?(?:, ` + ruleID + `(?: \([^)]*\))?)*)$`)
	hasWord       = regexp.MustCompile(`\((?:MUST|SHOULD|MAY)\)`) // the same
	onlySpace     = regexp.MustCompile(`^` + space + `*$`)
	inBrackets    = regexp.MustCompile(` \([^)]*\)`)
	lineEnds      = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

// Rule is one rule heading of a layer.
type Rule struct {
	ID, Word, Title string // the word is MUST, SHOULD or MAY
	Tightens        []string
	Level           string // the repository that owns it
	Where           string // its file and line

	place int // of its level in the chain, since two levels may have one name
	order int // among the rules of the chain
}

// finding is a problem that counts only when a rule of the chain has the prefix; the empty one always counts.
type finding struct {
	Problem
	prefix string
}

// parsed is what parseRules gives.
type parsed struct {
	rules    []Rule
	findings []finding
}

// parseRules reads the rule headings of one level: "## <ID> (MUST|SHOULD|MAY) <title>", outside fenced blocks. A heading
// that a reader takes for a rule and that is not in that form is a problem, and so is a Tightens line out of its place.
func parseRules(level Level) ([]Rule, []finding) {
	var rules []Rule
	var problems []finding
	for _, path := range level.Files.inStandards(markdown) {
		data := level.Files[path]
		if at := invalidUTF8(data); at >= 0 {
			problems = append(problems, finding{Problem: Problem{Level: level.Name, Where: path, Message: fmt.Sprintf("cannot be read: not UTF-8 (byte %d)", at)}})
			continue
		}
		lines := strings.Split(lineEnds.Replace(strings.TrimPrefix(string(data), "\ufeff")), "\n")
		where := func(at int) string { return fmt.Sprintf("%s:%d", path, at+1) }
		say := func(at int, message string) {
			problems = append(problems, finding{Problem: Problem{Level: level.Name, Where: where(at), Message: message}})
		}
		inRule, tightensAt := false, -1 // the Tightens line in its place under the last rule heading
		said := -1                      // the last one out of its place: an underlined line comes twice
		for _, l := range readMarkdown(lines, say) {
			line := lines[l.at]
			if (l.heading > 0 || inRule && l.at != tightensAt) && l.at != said && likeTightens.MatchString(strings.ToUpper(fold(l.text))) {
				say(l.at, "a Tightens line stands right under its rule heading, in the form 'Tightens: none' or 'Tightens: <ID>[ (<text>)], ...'")
				said = l.at
			}
			if l.heading == 0 {
				continue
			}
			inRule = inRule && l.heading > 2
			h := ruleHeading.FindStringSubmatch(line)
			if h == nil {
				text := fold(l.text)
				capitals := strings.ToUpper(text)
				prefix, other := "", "start the heading with another word"
				switch {
				case hasWord.MatchString(capitals) || hasWord.MatchString(strings.ToUpper(l.text)):
					other = "a heading with no (MUST), (SHOULD) or (MAY) in it"
				case looksLikeRule.MatchString(line) || startsLikeID.MatchString(text):
				case startsWithID.MatchString(capitals): // in small letters it may be a word, such as sha-256
					prefix, _, _ = strings.Cut(capitals, "-")
				default:
					continue
				}
				if strings.Contains(l.text, "\n") {
					line = l.text
				}
				say(l.at, fmt.Sprintf("rule heading does not parse: %q (want '## <ID> (MUST|SHOULD|MAY) <title>', or %s)", line, other))
				problems[len(problems)-1].prefix = prefix
				continue
			}
			var tightens []string
			inRule, tightensAt = true, -1
			if j := nextContent(lines, l.at+1); j >= 0 {
				if t := tightensLine.FindStringSubmatch(lines[j]); t != nil {
					tightensAt = j
					if !tightensBody.MatchString(t[1]) {
						say(j, fmt.Sprintf("Tightens line does not parse: %q (want 'Tightens: none' or 'Tightens: <ID>[ (<text>)], ...')", lines[j]))
					} else if t[1] != "none" {
						tightens = findID.FindAllString(inBrackets.ReplaceAllString(t[1], ""), -1)
					}
				}
			}
			rules = append(rules, Rule{ID: h[1], Word: h[2], Title: h[3], Tightens: tightens, Level: level.Name, Where: where(l.at)})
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
		if !onlySpace.MatchString(lines[i]) {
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
	all, findings := make([][]Rule, len(chain)), make([][]finding, len(chain))
	used := map[string]bool{"": true} // the prefixes of the whole chain
	for n, level := range chain {
		if level.parsed != nil {
			all[n], findings[n] = slices.Clone(level.parsed.rules), slices.Clone(level.parsed.findings)
			for i := range all[n] { // the name may have changed since
				all[n][i].Level = level.Name
			}
			for i := range findings[n] {
				findings[n][i].Level = level.Name
			}
		} else {
			all[n], findings[n] = parseRules(level)
		}
		for _, r := range all[n] {
			prefix, _, _ := strings.Cut(r.ID, "-")
			used[prefix] = true
		}
	}
	for n, level := range chain {
		for _, f := range findings[n] {
			if used[f.prefix] {
				problems = append(problems, f.Problem)
			}
		}
		add := func(r Rule, format string, args ...any) {
			problems = append(problems, Problem{Level: level.Name, Where: r.Where, Message: fmt.Sprintf(format, args...)})
		}
		var kept []Rule
		here := map[string]bool{} // the IDs that this level brings
		for _, r := range all[n] {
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
			r.place, r.order = n, len(byID)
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
