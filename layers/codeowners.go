package layers

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/ouroboric-dev/gungnir/schema"
)

// codeOwnerFiles are the places of a code owners file, in the order in which GitHub looks. It reads the first alone.
var codeOwnerFiles = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

const mostOwners = 3_000_000 // bytes; GitHub reads a file that is smaller

// anOwner is @<user>, @<organisation>/<team> or an address of mail.
var anOwner = regexp.MustCompile("^(@[A-Za-z0-9][A-Za-z0-9_-]*(/[A-Za-z0-9._-]+)?|[A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+@[A-Za-z0-9-]+(\\.[A-Za-z0-9-]+)+)$")

// checkOwners warns when nobody owns the hierarchy file in the working tree whose top is the folder, so that GitHub asks
// nobody in particular to approve a change of it. It warns too when it cannot tell which file GitHub would read.
func (c *resolver) checkOwners(ctx context.Context, top, name string) ([]Problem, error) {
	var places []string // each file, after its folder
	for _, path := range codeOwnerFiles {
		if dir := filepath.Dir(path); dir != "." {
			places = append(places, dir)
		}
		places = append(places, path)
	}
	var patterns []string
	for _, path := range places {
		patterns = append(patterns, `:(top,glob)\`+path) // with the \ a folder does not stand for all that is in it
	}
	indexes, err := c.git.tracked(ctx, top, patterns...)
	if err != nil {
		return nil, err
	}
	tracked := map[string]bool{}
	for _, index := range indexes {
		for entry := range strings.SplitSeq(index.text, "\x00") {
			about, path, _ := strings.Cut(entry, "\t")
			// A folder is there only as a link or a submodule, and what stands in it on this machine is not in the repository.
			tracked[path] = slices.Contains(codeOwnerFiles, path) || !strings.HasPrefix(about, "100")
		}
	}
	where := codeOwnerFiles[0]
	for _, path := range places {
		folder := !slices.Contains(codeOwnerFiles, path)
		info, err := os.Lstat(filepath.Join(top, path))
		if folder && !tracked[path] && err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			continue
		}
		if !tracked[path] && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)) {
			continue
		}
		where = path
		if !folder && err == nil && info.Mode().IsRegular() && info.Size() < mostOwners {
			if text, err := os.ReadFile(filepath.Join(top, path)); err == nil && isOwned(string(text), schema.HierarchyFile) {
				return nil, nil
			}
		}
		break
	}
	return []Problem{{Level: name, Where: where, Message: "no code owners entry for " + schema.GuardrailsFolder + "/", Warning: true}}, nil
}

// isOwned reports whether the last line of a code owners file that covers the path names an owner, and nothing else but
// owners, for GitHub may leave out such a line. A pattern with a ! or a [ is none to GitHub, and covers nothing here. Of a
// line with a \ or with a pattern that is no text it cannot tell, so only a line after it counts. A byte order mark
// puts the whole file in doubt.
func isOwned(text, path string) bool {
	if strings.HasPrefix(text, "\ufeff") {
		return false
	}
	space := func(r rune) bool { return r == ' ' || r == '\t' }
	lines := strings.Split(text, "\n")
	for _, line := range slices.Backward(lines) {
		fields := strings.FieldsFunc(strings.TrimSuffix(line, "\r"), space)
		if n := slices.IndexFunc(fields, func(f string) bool { return f[0] == '#' }); n >= 0 {
			fields = fields[:n]
		}
		if len(fields) == 0 {
			continue
		}
		covered, err := coveredBy(fields[0])
		if err != nil || slices.ContainsFunc(fields, func(f string) bool { return strings.Contains(f, `\`) }) {
			return false
		}
		if covered.MatchString(path) {
			return len(fields) > 1 && !slices.ContainsFunc(fields[1:], func(owner string) bool { return !anOwner.MatchString(owner) })
		}
	}
	return false
}

// coveredBy is the expression for the paths that a pattern of a code owners file covers. A pattern with a / before its end
// starts at the top, and any other one stands in every folder. It covers what is below a folder that it names, but for a
// last part of stars alone.
func coveredBy(pattern string) (*regexp.Regexp, error) {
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
	case strings.Trim(parts[len(parts)-1], "*") != "":
		b.WriteString("(?:/.+)?")
	}
	return regexp.Compile(b.String() + "$")
}
