// Command guardrails reports what each repo's guardrails.yaml guards.
//
//	guardrails check DIR...
//
// For each repo DIR it loads guardrails.yaml and lists the repo's tracked paths (git ls-files, where a submodule
// is one entry). It prints one line per guarded entry, DIR<TAB>PATTERN<TAB>N files<TAB>WHY, with a final
// <TAB>UNMATCHED when the pattern matches no tracked path, and "DIR: guards nothing" when the file is absent.
// After them it prints one line per suite entry, DIR<TAB>suite PATTERN<TAB>N files<TAB>TESTS-REGEXP, with the
// same UNMATCHED ending. A DIR that is not the top of a git work tree (an uninitialised submodule, an empty
// folder) is refused like a missing one.
// Exit 0 when every file is valid and every pattern matches; 1 when a pattern matches nothing or a file is
// invalid or a repo cannot be listed; 2 on usage.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 || args[0] != "check" {
		fmt.Fprintln(stderr, "usage: guardrails check DIR...")
		return 2
	}
	code := 0
	for _, dir := range args[1:] {
		unmatched, err := check(dir, stdout)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", dir, err)
		}
		if unmatched || err != nil {
			code = 1
		}
	}
	return code
}

// check prints the lines of one repo and reports whether a pattern matched nothing.
func check(dir string, stdout io.Writer) (unmatched bool, err error) {
	info, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("not a directory")
	}
	if err := topOfWorkTree(dir); err != nil {
		return false, err
	}
	g, err := schema.LoadGuardrails(dir)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stdout, "%s: guards nothing\n", dir)
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(g.Guarded) == 0 {
		fmt.Fprintf(stdout, "%s: guards nothing\n", dir)
		return false, nil
	}
	out, err := exec.Command("git", "-C", dir, "ls-files", "-z").Output()
	if err != nil {
		return false, fmt.Errorf("git ls-files: %w", err)
	}
	var paths []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	for _, e := range g.Guarded {
		n := 0
		for _, p := range paths {
			if schema.MatchGlob(e.Path, p) {
				n++
			}
		}
		line := fmt.Sprintf("%s\t%s\t%d files\t%s", dir, e.Path, n, e.Why)
		if n == 0 {
			line += "\tUNMATCHED"
			unmatched = true
		}
		fmt.Fprintln(stdout, line)
	}
	for _, e := range g.Suite {
		n := 0
		for _, p := range paths {
			if schema.MatchGlob(e.Path, p) {
				n++
			}
		}
		line := fmt.Sprintf("%s\tsuite %s\t%d files\t%s", dir, e.Path, n, e.Tests)
		if n == 0 {
			line += "\tUNMATCHED"
			unmatched = true
		}
		fmt.Fprintln(stdout, line)
	}
	return unmatched, nil
}

// topOfWorkTree refuses a folder that is not the top of a git work tree. Inside a work tree, git answers for the
// parent, so an uninitialised submodule or an empty folder would be read as the parent's files.
func topOfWorkTree(dir string) error {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return errors.New("not a git work tree")
	}
	top, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if err != nil {
		return err
	}
	here, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if top != here {
		return fmt.Errorf("not the top of a git work tree (it is inside %s)", top)
	}
	return nil
}
