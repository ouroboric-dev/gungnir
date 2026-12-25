package layers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeOwners(t *testing.T) {
	const where = ".github/CODEOWNERS"
	for text, covered := range map[string]bool{
		"* @org/team":                             true,
		"/.ygg/ @org/team":                        true,
		".ygg/guardrails/ @org/team":              true,
		".ygg/guardrails/hierarchy.yaml me@x.org": true,
		"/.ygg @me":                               true,
		"/.ygg/** @me":                            true,
		"**/guardrails/ @me":                      true,
		"/.ygg/**/hierarchy.yaml @me":             true,
		"/**/hierarchy.yaml @me":                  true,
		"guardrails @me":                          true,
		"*.yaml @me":                              true,
		"/.ygg/guardrails/* @me":                  true,
		"/.ygg/guard*/ @me":                       true,
		"hierarchy.yam? @me":                      true,
		"* @a\n/.ygg/ @b\n":                       true,
		"/.ygg/\n* @a\n":                          true,
		"\ufeff* @me":                             true,
		"* @me # why\r\n":                         true,
		"* @a\n!/.ygg/\n":                         true, // GitHub leaves out a line that it does not take
		"* @a\n/.ygg/ team\n":                     true,
		"* @a\n/.ygg/ # nobody\n":                 false,
		"* @a\n/.ygg/\n":                          false,
		"/.ygg/ @a\n*\n":                          false,
		"# * @org/team":                           false,
		"":                                        false,
		"standards/ @org/team":                    false,
		"/guardrails/ @me":                        false,
		"/.ygg/* @me":                             false, // one folder deep alone
		"ygg/ @me":                                false,
		"hierarchy @me":                           false,
		"hierarchy.yaml/ @me":                     false,
		"/.ygg/guardrails/hierarchy?yam @me":      false,
		"/.YGG/ @me":                              false,
		"*.yml @me":                               false,
		"* team":                                  false,
		"/.ygg/[g]uardrails/ @me":                 false,
	} {
		s, own := threeLevels(t)
		own[where] = text
		dir := checkout(t, hub+"leaf", own)
		r := resolved(t, options(s, dir))
		if covered {
			expect(t, r.Problems)
			continue
		}
		if len(r.Problems) != 1 || r.Problems[0].String() != "leaf:"+where+": warning: no code owners entry for .ygg/guardrails/" {
			t.Errorf("%q: %v", text, r.Problems)
		}
	}

	// The first of the three places counts alone.
	s, own := threeLevels(t)
	places := []string{where, "CODEOWNERS", "docs/CODEOWNERS"}
	for n, place := range places {
		own := texts{up: own[up], place: "docs/ @x\n"}
		for _, later := range places[n+1:] {
			own[later] = "* @org/team\n"
		}
		dir := checkout(t, hub+"leaf", own)
		if r := resolved(t, options(s, dir)); len(r.Problems) != 1 || r.Problems[0].Where != place || !r.Problems[0].Warning {
			t.Errorf("%s: %v", place, r.Problems)
		}
		write(t, dir, place, "* @org/team\n")
		expect(t, resolved(t, options(s, dir)).Problems)
	}
	dir := checkout(t, hub+"leaf", texts{up: own[up]})
	if err := os.Remove(filepath.Join(dir, "CODEOWNERS")); err != nil {
		t.Fatal(err)
	}
	if r := resolved(t, options(s, dir)); len(r.Problems) != 1 || r.Problems[0].String() != "leaf:"+where+": warning: no code owners entry for .ygg/guardrails/" {
		t.Errorf("none: %v", r.Problems)
	}
	// A link and a file that is too large hold nothing that GitHub reads.
	write(t, dir, "real", "* @org/team\n")
	if err := os.Symlink("real", filepath.Join(dir, "CODEOWNERS")); err != nil {
		t.Fatal(err)
	}
	if r := resolved(t, options(s, dir)); len(r.Problems) != 1 || r.Problems[0].Where != "CODEOWNERS" {
		t.Errorf("a link: %v", r.Problems)
	}
	if err := os.Remove(filepath.Join(dir, "CODEOWNERS")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "CODEOWNERS", "* @org/team\n"+strings.Repeat("#\n", mostOwners/2))
	if r := resolved(t, options(s, dir)); len(r.Problems) != 1 || r.Problems[0].Where != "CODEOWNERS" {
		t.Errorf("a large file: %v", r.Problems)
	}
	// With no parent there is nothing to guard.
	write(t, dir, up, parent(""))
	expect(t, resolved(t, options(s, dir)).Problems)
}
