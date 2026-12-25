package layers

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// codeOwnerFiles are the places of a code owners file, in the order in which GitHub looks. It reads the first alone.
var codeOwnerFiles = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

const mostOwners = 3 << 20 // bytes; GitHub reads no larger file

var anOwner = regexp.MustCompile(`^(@[A-Za-z0-9][A-Za-z0-9_-]*(/[A-Za-z0-9._-]+)?|[^@\s]+@[^@\s]+)$`)

// checkOwners warns when nobody owns the hierarchy file in the working tree whose top is the folder, so that GitHub asks
// nobody in particular to approve a change of it.
func checkOwners(top, name string) []Problem {
	where := codeOwnerFiles[0]
	for _, path := range codeOwnerFiles {
		info, err := os.Lstat(filepath.Join(top, path))
		if err != nil {
			continue
		}
		if where = path; info.Mode().IsRegular() && info.Size() <= mostOwners {
			if text, err := os.ReadFile(filepath.Join(top, path)); err == nil && isOwned(string(text), schema.HierarchyFile) {
				return nil
			}
		}
		break
	}
	return []Problem{{Level: name, Where: where, Message: "no code owners entry for " + schema.GuardrailsFolder + "/", Warning: true}}
}

// isOwned reports whether the last line of a code owners file that covers the path names an owner. As GitHub does, it
// leaves out a line with an owner of no such form. A pattern with a ! or a [ is none to GitHub, and covers nothing here.
func isOwned(text, path string) bool {
	owned := false
	for line := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		good := true
		for _, owner := range fields[1:] {
			good = good && anOwner.MatchString(owner)
		}
		if good && coveredBy(fields[0]).MatchString(path) {
			owned = len(fields) > 1
		}
	}
	return owned
}

// coveredBy is the expression for the paths that a pattern of a code owners file covers. A pattern with a / before its end
// starts at the top, and any other one stands in every folder. It covers what is below a folder that it names, but for a
// last part that is * alone.
func coveredBy(pattern string) *regexp.Regexp {
	inside := strings.TrimSuffix(pattern, "/")
	parts := strings.Split(strings.TrimPrefix(inside, "/"), "/")
	var b strings.Builder
	b.WriteString("^")
	if !strings.Contains(inside, "/") {
		b.WriteString("(?:.*/)?")
	}
	for n, part := range parts {
		last := n == len(parts)-1
		switch {
		case part == "**" && last:
			b.WriteString(".+")
		case part == "**":
			b.WriteString("(?:.*/)?")
		default:
			b.WriteString(strings.NewReplacer(`\*`, "[^/]*", `\?`, "[^/]").Replace(regexp.QuoteMeta(part)))
			if !last {
				b.WriteString("/")
			}
		}
	}
	switch {
	case strings.HasSuffix(pattern, "/"):
		b.WriteString("/.+")
	case parts[len(parts)-1] != "*" && parts[len(parts)-1] != "**":
		b.WriteString("(?:/.+)?")
	}
	return regexp.MustCompile(b.String() + "$")
}
