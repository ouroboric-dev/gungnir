package layers

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Print writes what Resolve gave, and returns the exit code of the check: 0 with no problem, 1 with one, and 2 when it could
// not check all, or not print, and found none. Each line begins with the word of the command. What could not be checked goes to stderr.
func Print(stdout, stderr io.Writer, word string, r *Result, err error) int {
	var unsure []string
	var out, errs strings.Builder
	if err != nil {
		for line := range strings.SplitSeq(err.Error(), "\n") { // each is safe to print (Resolve)
			unsure = append(unsure, line)
			fmt.Fprintf(&errs, "%s: %s\n", word, line)
		}
	}
	_, _ = io.WriteString(stderr, errs.String())
	if r == nil {
		return 2
	}
	problems, warnings := 0, 0
	named := map[string]bool{}
	for _, p := range r.Problems {
		fmt.Fprintf(&out, "%s: %s\n", word, p)
		named[p.Level] = true
		if p.Warning {
			warnings++
		} else {
			problems++
		}
	}
	for _, l := range r.Below {
		if !named[l.Name] && !slices.ContainsFunc(unsure, l.isIn) {
			fmt.Fprintf(&out, "%s: %s: ok\n", word, onOneLine(l.Name))
		}
	}
	chain := make([]string, len(r.Chain))
	for n, l := range r.Chain {
		chain[n] = onOneLine(l.Name)
	}
	code, sum := 0, "ok ("+count(warnings, "warning")+")"
	switch {
	case err != nil:
		code, sum = 2, count(problems, "problem")+", and not all could be checked"
	case problems > 0:
		sum = count(problems, "problem")
	}
	if problems > 0 {
		code = 1
	}
	fmt.Fprintf(&out, "%s: %s; chain: %s\n", word, sum, strings.Join(chain, " > "))
	if _, err := io.WriteString(stdout, out.String()); err != nil && code == 0 {
		return 2 // nobody saw that it passed
	}
	return code
}

// isIn reports whether a line of an error is about the repository, or about a commit of it. The line may write its address
// in another way than the list by which it was found first.
func (l Level) isIn(line string) bool {
	if strings.HasPrefix(line, onOneLine(l.Name)+": ") {
		return true
	}
	rest, _ := strings.CutPrefix(line, "cannot check ")
	address, _, _ := strings.Cut(rest, ": ")
	a, err := schema.ParseRemote(address, schema.Address{})
	return err == nil && key(a) == key(l.Addr)
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}
