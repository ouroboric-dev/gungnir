package layers

import (
	"fmt"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// mostAhead is how many days after today an entry in joining may end.
const mostAhead = 30

// entries judges the entries in joining of a layer, as far as this takes no look at the children, and returns the last day
// of each good one, by the key of its repository.
func (c *resolver) entries(by *node, now time.Time) (map[string]string, []Problem) {
	var problems []Problem
	good := map[string]string{}
	listed := map[string]child{}
	for _, l := range by.children {
		listed[l.key] = l
	}
	// Days in this form stand in the order of their text.
	today, last := now.UTC().Format(time.DateOnly), now.UTC().AddDate(0, 0, mostAhead).Format(time.DateOnly)
	for _, j := range by.hierarchy.Joining {
		say := func(format string, args ...any) {
			problems = append(problems, joiningProblem(by, format, args...))
		}
		k := key(j.Repository)
		l, ok := listed[k]
		name := l.name
		if n := c.known[k]; n != nil {
			name = n.level.Name
		}
		switch {
		case !ok:
			say("%s is no child of %s", j.Repository, by.level.Name)
		case j.Until < today:
			say("%s: %s is over", name, j.Until)
		case j.Until > last:
			say("%s: %s is more than %d days ahead", name, j.Until, mostAhead)
		default:
			good[k] = j.Until
		}
	}
	return good, problems
}

func joiningProblem(by *node, format string, args ...any) Problem {
	return Problem{Level: by.level.Name, Where: schema.HierarchyFile, Message: "joining: " + cutAt(fmt.Sprintf(format, args...), 1000)}
}
