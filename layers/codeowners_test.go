package layers

import (
	"fmt"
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
		"* @me # why\r\n":                         true,
		"* @a\n!/.ygg/\n":                         true,  // GitHub leaves out a line that it does not take
		"* @a\n/.ygg/ team\n":                     false, // GitHub may leave out the line, or not
		"* @a\n/.ygg/ @b team\n":                  false,
		"/.ygg/ team\n* @a\n":                     true,
		"* @a\n/docs/ team\n":                     true,
		"/.ygg/*** @me":                           false,
		"/.ygg/**** @me":                          false,
		"*** @me":                                 true,
		"/.ygg/guardrails/*** @me":                true,
		"* @a\n/.ygg/ # nobody\n":                 false,
		"* @a\n/.ygg/\n":                          false,
		"/.ygg/ @a\n*\n":                          false,
		"# * @org/team":                           false,
		"":                                        false,
		"\ufeff* @me":                             false, // GitHub may take the mark for a part of the line, or not
		"\ufeff\n* @me":                           false,
		"/.ygg/\xe9/ @a":                          false,
		"* @a\n/.ygg/\xe9/ @a":                    false,
		"/.ygg/\xe9/ @a\n* @a":                    true,
		"* @a\n/x\\ y/ @a":                        false,
		"/x\\ y/ @a\n* @a":                        true,
		"* @a # \\":                               true,
		"* @a#b":                                  false,
		"* @a\n* @b#c":                            false,
		"* @me\r\n":                               true,
		"* @a\t#b":                                true,
		"/.ygg#/ @b\n":                            false,
		"* @a\n/.ygg/#x\n":                        true,
		"* me@localhost":                          false,
		"* me@x..org":                             false,
		"* me@x.org\u00a0":                        false,
		"*\u00a0@me":                              false,
		"*\v@me":                                  false,
		"*\t@me":                                  true,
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
	write(t, dir, "CODEOWNERS", "* @org/team\n"+strings.Repeat("#", 3_000_000-len("* @org/team\n")))
	if r := resolved(t, options(s, dir)); len(r.Problems) != 1 || r.Problems[0].Where != "CODEOWNERS" {
		t.Errorf("a large file: %v", r.Problems)
	}
	write(t, dir, "CODEOWNERS", "* @org/team\n"+strings.Repeat("#", 3_000_000-len("* @org/team\n")-1))
	expect(t, resolved(t, options(s, dir)).Problems)
	// With no parent there is nothing to guard.
	write(t, dir, up, parent(""))
	expect(t, resolved(t, options(s, dir)).Problems)
}

// What the check cannot tell of an earlier place ends in the warning, though a later one covers the file.
func TestCodeOwnersInDoubt(t *testing.T) {
	const all = "* @org/team\n"
	remove := func(t *testing.T, dir, path string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
	}
	link := func(t *testing.T, dir, path string) {
		t.Helper()
		if err := os.Symlink("elsewhere", filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		own    texts
		change func(t *testing.T, dir string)
		where  string // of the warning, if any
	}{
		"a link at .github":                          {texts{"CODEOWNERS": all}, func(t *testing.T, dir string) { link(t, dir, ".github") }, ".github"},
		"a link at docs, after the file that counts": {texts{"CODEOWNERS": all}, func(t *testing.T, dir string) { link(t, dir, "docs") }, ""},
		"a link at docs to a folder with the file": {texts{"elsewhere/CODEOWNERS": all, "CODEOWNERS": ""}, func(t *testing.T, dir string) {
			remove(t, dir, "CODEOWNERS")
			link(t, dir, "docs")
		}, "docs"},
		"a file at .github": {texts{"CODEOWNERS": all, ".github": ""}, func(*testing.T, string) {}, ""},
		"a file that is not checked out": {texts{"CODEOWNERS": all, ".github/CODEOWNERS": all}, func(t *testing.T, dir string) {
			gitIn(t, filepath.Join(dir, ".git"), nil, "--work-tree="+dir, "add", ".github/CODEOWNERS")
			remove(t, dir, ".github")
		}, ".github/CODEOWNERS"},
		"a file whose removal is staged": {texts{"CODEOWNERS": all, ".github/CODEOWNERS": all}, func(t *testing.T, dir string) {
			remove(t, dir, ".github")
		}, ""},
		"a submodule at .github": {texts{"CODEOWNERS": all}, func(t *testing.T, dir string) {
			gitIn(t, filepath.Join(dir, ".git"), nil, "update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("a", 40)+",.github")
		}, ".github"},
		"a submodule at .github that is checked out": {texts{"CODEOWNERS": all, ".github/CODEOWNERS": all}, func(t *testing.T, dir string) {
			gitIn(t, filepath.Join(dir, ".git"), nil, "update-index", "--add", "--cacheinfo", submoduleMode+","+strings.Repeat("a", 40)+",.github")
		}, ".github"},
		"a folder that cannot be opened": {texts{"CODEOWNERS": all, ".github/x": ""}, func(t *testing.T, dir string) {
			if os.Getuid() == 0 {
				t.Skip("root opens every folder")
			}
			if err := os.Chmod(filepath.Join(dir, ".github"), 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, ".github"), 0o755) })
		}, ".github/CODEOWNERS"},
	} {
		t.Run(name, func(t *testing.T) {
			s, own := threeLevels(t)
			c.own[up] = own[up]
			dir := checkout(t, hub+"leaf", c.own)
			c.change(t, dir)
			r := resolved(t, options(s, dir))
			if c.where == "" {
				expect(t, r.Problems)
			} else if len(r.Problems) != 1 || r.Problems[0].String() != "leaf:"+c.where+": warning: no code owners entry for .ygg/guardrails/" {
				t.Errorf("%v", r.Problems)
			}
		})
	}
}

// The index is asked for the places alone, not for all that is in their folders.
func TestCodeOwnersBesideManyFiles(t *testing.T) {
	s, own := threeLevels(t)
	dir := checkout(t, hub+"leaf", texts{up: own[up], "CODEOWNERS": "* @org/team\n"})
	git := filepath.Join(dir, ".git")
	blob := gitIn(t, git, strings.NewReader("x"), "hash-object", "-w", "--stdin")
	var index strings.Builder
	for n := range 50_000 { // more than one listing may hold
		fmt.Fprintf(&index, "100644 %s\tdocs/%s%d\n", blob, strings.Repeat("x", 200), n)
	}
	gitIn(t, git, strings.NewReader(index.String()), "update-index", "--index-info")
	expect(t, resolved(t, options(s, dir)).Problems)
}
