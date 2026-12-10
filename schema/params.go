package schema

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ParamKind is what a parameter's value is: count, duration, tokens, role, switch, step, steps, loop or graph.
type ParamKind string

const (
	ParamCount    ParamKind = "count"
	ParamDuration ParamKind = "duration"
	ParamTokens   ParamKind = "tokens"
	ParamRole     ParamKind = "role"
	ParamSwitch   ParamKind = "switch"
	ParamStep     ParamKind = "step"
	ParamSteps    ParamKind = "steps"
	ParamLoop     ParamKind = "loop"
	ParamGraph    ParamKind = "graph"
)

// Param is the declaration of one parameter of a part (spec §3.5).
type Param struct {
	Kind    ParamKind `yaml:"kind"`
	Default any       `yaml:"default"`
	Min     *int      `yaml:"min"`
	Max     *int      `yaml:"max"`
	Sets    string    `yaml:"sets"`
}

var (
	roleName     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	durationText = regexp.MustCompile(`^[1-9][0-9]*(ms|s|m|h)$`)
)

// Value checks v against the parameter's kind and bounds and returns it normalised: an int for count and
// tokens, a Duration, a string for role, step, loop and graph (a valid reference for the last three), a bool for
// switch, a []string of valid references for steps. A value given as text (from --set) is read as the kind says: a
// steps value as references between commas, each trimmed, none empty.
func (p Param) Value(v any) (any, error) {
	switch p.Kind {
	case ParamCount:
		n, err := toInt(v)
		if err != nil {
			return nil, err
		}
		if p.Min == nil || p.Max == nil {
			return nil, fmt.Errorf("a count parameter needs min and max")
		}
		if n < *p.Min || n > *p.Max {
			return nil, fmt.Errorf("%d is outside %d to %d", n, *p.Min, *p.Max)
		}
		return n, nil
	case ParamTokens:
		n, err := toInt(v)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, fmt.Errorf("%d is below 0", n)
		}
		return n, nil
	case ParamDuration:
		switch d := v.(type) {
		case Duration:
			if d <= 0 {
				return nil, fmt.Errorf("a duration must be above zero")
			}
			return d, nil
		case string:
			if !durationText.MatchString(d) {
				return nil, fmt.Errorf("%q is not a duration such as 30m", d)
			}
			t, err := time.ParseDuration(d)
			if err != nil {
				return nil, err
			}
			return Duration(t), nil
		}
		return nil, fmt.Errorf("%v is not a duration such as 30m", v)
	case ParamRole:
		s, ok := v.(string)
		if !ok || !roleName.MatchString(s) {
			return nil, fmt.Errorf("%v is not a role name", v)
		}
		return s, nil
	case ParamSwitch:
		switch b := v.(type) {
		case bool:
			return b, nil
		case string:
			if x, err := strconv.ParseBool(b); err == nil {
				return x, nil
			}
		}
		return nil, fmt.Errorf("%v is not true or false", v)
	case ParamStep, ParamLoop, ParamGraph:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("%v is not a %s reference", v, p.Kind)
		}
		if _, err := ParseRef(s); err != nil {
			return nil, err
		}
		return s, nil
	case ParamSteps:
		var items []string
		switch l := v.(type) {
		case []string:
			items = l
		case []any:
			for _, e := range l {
				s, ok := e.(string)
				if !ok {
					return nil, fmt.Errorf("%v is not a step reference", e)
				}
				items = append(items, s)
			}
		case string:
			// --set gives the list as text: references between commas, each trimmed.
			for _, s := range strings.Split(l, ",") {
				items = append(items, strings.TrimSpace(s))
			}
		default:
			return nil, fmt.Errorf("%v is not a list of step references", v)
		}
		if len(items) == 0 {
			return nil, fmt.Errorf("the list of steps is empty")
		}
		out := make([]string, 0, len(items))
		for i, s := range items {
			if s == "" {
				return nil, fmt.Errorf("item %d of the list is empty: write step references between commas", i+1)
			}
			if _, err := ParseRef(s); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown kind %q", p.Kind)
}

func toInt(v any) (int, error) {
	switch n := v.(type) {
	case int:
		return n, nil
	case int64:
		return int(n), nil
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
			return int(n), nil
		}
	case string:
		if i, err := strconv.Atoi(n); err == nil {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%v is not a whole number", v)
}

// checkParams enforces spec §3.5 on the params of a part of the given kind ("step" or "loop"): each sets one of
// the part's own fields, of a kind that fits; its default satisfies its kind; and a field it sets is not also in
// written. fits maps a field to the kinds that may set it.
func checkParams(part string, params map[string]Param, fits map[string][]ParamKind, written func(field string) bool) error {
	names := make([]string, 0, len(params))
	for n := range params {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		p := params[n]
		field := p.Sets
		if strings.HasPrefix(field, "switches.") {
			if !roleName.MatchString(strings.TrimPrefix(field, "switches.")) {
				return fmt.Errorf("parameter %s of %s sets %s, which no parameter may set", n, part, p.Sets)
			}
			field = "switches.<name>"
		}
		kinds, ok := fits[field]
		if !ok {
			return fmt.Errorf("parameter %s of %s sets %s, which no parameter may set", n, part, p.Sets)
		}
		if !slices.Contains(kinds, p.Kind) {
			return fmt.Errorf("parameter %s of %s sets %s, which a %s parameter cannot set", n, part, p.Sets, p.Kind)
		}
		if err := checkParamDecl(part, n, p); err != nil {
			return err
		}
		if written(p.Sets) {
			return fmt.Errorf("parameter %s of %s sets %s, which %s also writes: a field is either written or set by a parameter, never both", n, part, p.Sets, part)
		}
	}
	return nil
}

// checkParamDecl checks one declaration on its own: min and max on a count only, and both there, in order; and a
// default that satisfies the kind and the bounds.
func checkParamDecl(part, n string, p Param) error {
	if (p.Min != nil || p.Max != nil) && p.Kind != ParamCount {
		return fmt.Errorf("parameter %s of %s: min and max belong to a count parameter, not a %s", n, part, p.Kind)
	}
	if p.Kind == ParamCount {
		if p.Min == nil || p.Max == nil {
			return fmt.Errorf("parameter %s of %s: a count needs min and max", n, part)
		}
		if *p.Min > *p.Max {
			return fmt.Errorf("parameter %s of %s: min %d is above max %d", n, part, *p.Min, *p.Max)
		}
	}
	if p.Default == nil {
		return fmt.Errorf("parameter %s of %s has no default", n, part)
	}
	if _, err := p.Value(p.Default); err != nil {
		return fmt.Errorf("parameter %s of %s: its default: %w", n, part, err)
	}
	return nil
}
