// Package layers checks a repository against the layers above it (change layers-resolve-show-check): the rules of each
// layer, and the data files that a lower layer may only tighten.
package layers

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Level is one repository of a chain, as the check reads it: from a working tree, or from a fetched commit. A chain
// stands from the top down.
type Level struct {
	Name  string            // how a message names it: the repository's last segment, such as odin, or <host>/<path> where two have one
	Addr  schema.Address    // the zero value when it is not known
	Files Files             // the regular files that the check reads (isRead)
	Odd   []Odd             // everything else that was found where the check reads
	At    string            // the commit; empty for a working tree
	Pins  map[string]string // the commit of each submodule of .gitmodules, by its path; nil for a working tree

	parsed *parsed // the rules, when their files are not kept
}

// Files holds the text of files by path from the repository's top, with / between the parts.
type Files map[string][]byte

// Problem is one thing that the check found.
type Problem struct {
	Level   string // the repository whose file holds it
	Where   string // the file, and the line where there is one: standards/a.md:1
	Message string
	Warning bool
}

func (p Problem) String() string {
	kind := ""
	if p.Warning {
		kind = "warning: "
	}
	return onOneLine(p.Level + ":" + p.Where + ": " + kind + p.Message)
}

// onOneLine writes each character that does not print as its number, since names and text of a layer stand in a problem:
// none may start a line, where GitHub reads ::error:: as a command, or reach a terminal as a control character.
func onOneLine(s string) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "\ufffd") {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

const (
	standards     = "standards"
	exceptions    = "urd/exceptions.yaml" // relative to standards/, as the data files are named
	gitmodules    = ".gitmodules"
	lintConfig    = ".pre-commit-config.yaml"
	markdown      = ".md"
	yamlExtension = ".yaml"
	largest       = 1 << 20 // bytes of a file; the strict YAML reader has the same limit
)

// isRead reports whether the check reads a file at the path.
func isRead(path string) bool {
	switch path {
	case schema.HierarchyFile, gitmodules, lintConfig:
		return true
	}
	return isBelow(path, standards) && (strings.HasSuffix(path, markdown) || strings.HasSuffix(path, yamlExtension))
}

func isBelow(path, folder string) bool { return strings.HasPrefix(path, folder+"/") }

// inStandards returns the files below standards/ with the extension, in the order of their folders and names.
func (f Files) inStandards(extension string) []string {
	var paths []string
	for path := range f {
		if isBelow(path, standards) && strings.HasSuffix(path, extension) {
			paths = append(paths, path)
		}
	}
	slices.SortFunc(paths, func(a, b string) int { return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/")) })
	return paths
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
