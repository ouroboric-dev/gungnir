package schema

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// StepPattern is one step pattern of a realm's list: a Cucumber Expression, read as @cucumber/cucumber-expressions
// reads it, of a subset: literal text, {string} and {int}. Outside it, and refused by name: any other parameter type,
// optional text ( ), alternation /, and the escape \, so a pattern never holds those four characters literally.
type StepPattern struct {
	source string
	re     *regexp.Regexp
	kinds  []string // the parameter types, in order
}

// The regular expressions of the parameter types, copied from @cucumber/cucumber-expressions 19.0.0 (the version
// playwright-bdd 9.2.1 pins), src/defineDefaultParameterTypes.ts: STRING_REGEXP and INTEGER_REGEXPS. JavaScript's .
// matches no line break (\n, \r, U+2028, U+2029) and Go's matches all but \n, so the . is spelled out.
const (
	stepStringRegexp = `("([^"\\]*(\\[^\n\r\x{2028}\x{2029}][^"\\]*)*)"|'([^'\\]*(\\[^\n\r\x{2028}\x{2029}][^'\\]*)*)')`
	stepIntRegexp    = `((?:-?\d+)|(?:\d+))`
)

// stepUnquote is the library's transformer of a {string}: an escaped quote of either kind is the quote.
var stepUnquote = strings.NewReplacer(`\"`, `"`, `\'`, `'`)

// NewStepPattern reads a step pattern, or says why it is outside the subset: the error is the reason alone, as the
// corpus's expressions.json gives it.
func NewStepPattern(expr string) (StepPattern, error) {
	p := StepPattern{source: expr}
	if expr == "" {
		return p, errors.New("the pattern is empty")
	}
	var b strings.Builder
	b.WriteString("^")
	for rest := expr; rest != ""; {
		i := strings.IndexAny(rest, `\()/{}`)
		if i < 0 {
			i = len(rest)
		}
		b.WriteString(regexp.QuoteMeta(rest[:i]))
		if rest = rest[i:]; rest == "" {
			break
		}
		var problem string
		switch rest[0] {
		case '\\':
			problem = `\ an escape is outside the step pattern subset`
		case '(', ')':
			problem = "( ) optional text is outside the step pattern subset"
		case '/':
			problem = "/ alternation is outside the step pattern subset"
		case '}':
			problem = "a } with no { before it"
		case '{':
			end := strings.IndexByte(rest, '}')
			if end < 0 {
				problem = "a { with no } after it"
				break
			}
			switch kind := rest[1:end]; kind {
			case "string":
				b.WriteString(stepStringRegexp)
				p.kinds = append(p.kinds, kind)
			case "int":
				b.WriteString(stepIntRegexp)
				p.kinds = append(p.kinds, kind)
			default:
				problem = fmt.Sprintf("the parameter type {%s} is outside the step pattern subset: use {string} or {int}", kind)
			}
			rest = rest[end+1:]
		}
		if problem != "" {
			return p, errors.New(problem)
		}
	}
	b.WriteString("$")
	p.re = regexp.MustCompile(b.String())
	return p, nil
}

func mustStepPattern(expr string) StepPattern {
	p, err := NewStepPattern(expr)
	if err != nil {
		panic(err)
	}
	return p
}

// String returns the pattern as written.
func (p StepPattern) String() string { return p.source }

// Match tells whether the step's text matches the pattern, and returns its arguments in order, as the library gives
// them: a {string} without its quotes, an escaped quote unescaped, and an {int} as written.
func (p StepPattern) Match(text string) ([]string, bool) {
	if p.re == nil {
		return nil, false
	}
	m := p.re.FindStringSubmatchIndex(text)
	if m == nil {
		return nil, false
	}
	args := make([]string, 0, len(p.kinds))
	g := 1 // the group of the next parameter
	for _, kind := range p.kinds {
		switch kind {
		case "string": // groups: the parameter, its double-quoted text and repeat, its single-quoted text and repeat
			var s string
			if dq := m[2*(g+1):]; dq[0] >= 0 {
				s = text[dq[0]:dq[1]]
			} else if sq := m[2*(g+3):]; sq[0] >= 0 {
				s = text[sq[0]:sq[1]]
			}
			args = append(args, stepUnquote.Replace(s))
			g += 5
		case "int":
			args = append(args, text[m[2*g]:m[2*g+1]])
			g++
		}
	}
	return args, true
}

// ParseStepPatterns reads a file of step patterns, the file a realm's pack.yaml names: one pattern per line, its
// spaces and tabs around it taken away, with blank lines and lines that start with # skipped. It refuses a file with
// no pattern, and names the line of a pattern outside the subset.
func ParseStepPatterns(text string) ([]StepPattern, error) {
	var out []StepPattern
	for i, line := range strings.Split(text, "\n") {
		line = strings.Trim(line, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p, err := NewStepPattern(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: the step pattern %s: %w", i+1, line, err)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("the file holds no step pattern")
	}
	return out, nil
}
