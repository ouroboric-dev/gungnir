package layers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// mostLevels is the longest chain, with the repository that is checked.
const mostLevels = 100

const github = "https://github.com"

var ownerAndName = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// Options says what Resolve checks. A flag is nil when it was not given: an empty value is a wrong one, so that a hook
// with --parent and nothing after it does not lose its lock without a word.
type Options struct {
	Dir    string  // any folder of the repository; "" is the current one
	Repo   *string // the <owner>/<repository> that is checked
	Parent *string // the one that must be its parent
	Source Source  // nil is git
	Now    time.Time
	Flags  Flags // the zero value is that of the command layers
}

// Flags are the names by which the messages call the options. A program that has no such option as Repo leaves it
// empty, and the messages do not ask for it.
type Flags struct{ Repo, Parent string }

// give is the request for the name of the repository, before what else would help.
func (f Flags) give(or string) string {
	if f.Repo == "" {
		return or
	}
	return "give " + f.Repo + " <owner>/<repository>, or " + or
}

// Result is a chain that was read, and what the check found in it.
type Result struct {
	Chain    []Level // the last one is the working tree
	Rules    []Rule  // in the order of the chain
	Data     Merged
	Problems []Problem
}

// Resolve reads the chain of a repository and checks it. With a scope that could not be checked, both are there: the
// error is printed beside the problems, and the exit code is 1 with a problem, else 2. With any other error the Result
// is nil and the exit code 2. Each line of an error is safe to print.
func Resolve(ctx context.Context, o Options) (*Result, error) {
	c := &resolver{git: newGitSource(), source: o.Source}
	if c.source == nil {
		c.source = c.git
	}
	r, unsure, err := c.resolve(ctx, o)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil:
		return nil, errors.New(onOneLine(err.Error()))
	}
	return r, unsure
}

type resolver struct {
	git    *gitSource // for the repository that is checked, and to read a .gitmodules
	source Source     // of the layers
}

// resolve is Resolve, with the error of a scope beside any other.
func (c *resolver) resolve(ctx context.Context, o Options) (r *Result, unsure, err error) {
	var unknown error // why the address of the repository is not known
	flags := o.Flags
	if flags == (Flags{}) {
		flags = Flags{Repo: "--repo", Parent: "--parent"}
	}
	var repo, wanted schema.Address
	if o.Repo != nil {
		if repo, err = onServer(flags.Repo, github, *o.Repo); err != nil {
			return nil, nil, err
		}
	}
	if o.Parent != nil {
		if wanted, err = onServer(flags.Parent, github, *o.Parent); err != nil {
			return nil, nil, err
		}
	}
	top, err := c.top(ctx, cmp.Or(o.Dir, "."))
	if err != nil {
		return nil, nil, err
	}
	own, err := readTree(top, filepath.Base(top))
	if err != nil {
		return nil, nil, err
	}
	if own.Addr, unknown, err = c.identity(ctx, top, repo, flags); err != nil {
		return nil, nil, err
	}
	if unknown == nil {
		own.Name = own.Addr.Name()
	}
	hierarchy, err := hierarchyOf(own, own.Name)
	if err != nil {
		return nil, nil, err
	}
	indexes, err := c.git.tracked(ctx, top, false, atTop...)
	if err != nil {
		return nil, nil, err
	}
	for _, index := range indexes {
		gone := missing(own, index.text)
		if len(gone) == 0 {
			continue
		}
		more := ""
		if len(gone) > 1 {
			more = fmt.Sprintf(" (and %d more)", len(gone)-1)
		}
		return nil, nil, fmt.Errorf("%s: %s: is in %s and not in the working tree: bring it back, or stage its removal%s", own.Name, gone[0], index.name, more)
	}
	if (hierarchy.Parent != nil || o.Parent != nil) && unknown != nil {
		return nil, nil, unknown
	}
	chain, hierarchies, err := c.above(ctx, own, hierarchy)
	if err != nil {
		return nil, nil, err
	}
	nameApart(chain)

	r = &Result{Chain: chain}
	children := make([][]child, len(chain))
	var bad []Problem
	for n, level := range chain {
		var found []Problem
		if children[n], found, err = c.children(ctx, level, hierarchies[n]); err != nil {
			return nil, nil, err
		}
		bad = append(bad, found...)
	}
	checked := len(chain) - 1
	say := func(format string, args ...any) {
		r.Problems = append(r.Problems, Problem{Level: chain[checked].Name, Where: schema.HierarchyFile, Message: fmt.Sprintf(format, args...)})
	}
	if o.Parent != nil && (hierarchy.Parent == nil || !same(*hierarchy.Parent, wanted)) {
		found := "none"
		if hierarchy.Parent != nil {
			found = hierarchy.Parent.String()
		}
		say("the parent is %s, and %s wants %s", found, flags.Parent, wanted)
	}
	if checked > 0 && !lists(children[checked-1], chain[checked].Addr) {
		upper := chain[checked-1].Name
		say(`names %s as its parent, and %s does not list %s: add the line "- %s" to children: in %s of %s, or add it there as a submodule`,
			upper, upper, chain[checked].Name, asChild(chain[checked].Addr), schema.HierarchyFile, upper)
	}
	r.Problems = append(append(r.Problems, checkOdd(chain)...), bad...)
	byID, found := checkRules(chain)
	r.Problems = append(r.Problems, found...)
	for _, rule := range byID {
		r.Rules = append(r.Rules, rule)
	}
	slices.SortFunc(r.Rules, func(a, b Rule) int { return a.order - b.order })
	r.Data, found = checkData(chain)
	r.Problems = append(r.Problems, found...)
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	found, unsure = checkExceptions(chain, byID, checked, listedBelow(chain, children), now)
	r.Problems = append(r.Problems, found...)
	return r, unsure, nil
}

// onServer reads <owner>/<repository>, the value of a flag or a variable, as an address on a server.
func onServer(name, server, value string) (schema.Address, error) {
	if !ownerAndName.MatchString(value) {
		return schema.Address{}, fmt.Errorf("%s: not of the form <owner>/<repository>", name)
	}
	a, err := schema.ParseAddress(strings.TrimSuffix(server, "/") + "/" + value)
	if err != nil {
		return a, fmt.Errorf("%s: not of the form <owner>/<repository>: %w", name, err)
	}
	return a, nil
}

// top finds the top of the working tree that holds the folder. A missing hierarchy.yaml makes a repository the top of its
// own tree, so a folder that is in none must never pass for one.
func (c *resolver) top(ctx context.Context, dir string) (string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("%s: %s", dir, reason(err))
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s: is not a folder", dir)
	}
	at, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if at, err = filepath.EvalSymlinks(at); err != nil {
		return "", err
	}
	start := at
	for {
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			// git reads a folder of another owner only when the call names it, so git is asked at the folder with the .git.
			found, err := c.git.topAt(ctx, at)
			if err != nil { // such as a submodule whose repository is gone
				return "", fmt.Errorf("%s: is in no git repository that can be read: %w", dir, err)
			}
			if found != at { // git goes on to the repository around it, which is another one
				return "", fmt.Errorf("%s: is broken, or its working tree is another folder", filepath.Join(at, ".git"))
			}
			if at == start {
				return at, nil
			}
			below, err := filepath.Rel(at, start)
			if err != nil {
				return "", err
			}
			path, err := c.git.submoduleAt(ctx, at, below)
			if err != nil {
				return "", err
			}
			if path != "" {
				return "", fmt.Errorf("%s: is not checked out: it is in the submodule %s of %s", dir, path, at)
			}
			return at, nil
		}
		if at == filepath.Dir(at) {
			return "", fmt.Errorf("%s: is in no git repository", dir)
		}
		at = filepath.Dir(at)
	}
}

// identity is the address of the repository that is checked: that of the flag, else of GitHub's variables, else of the
// remote origin. unknown says why there is none, which stops only a check that needs it. Where the variables and origin
// name two repositories, either may be the wrong one, so it is not known.
func (c *resolver) identity(ctx context.Context, top string, flag schema.Address, flags Flags) (a schema.Address, unknown, err error) {
	if flag != (schema.Address{}) {
		return flag, nil, nil
	}
	origin, noOrigin, err := c.origin(ctx, top, flags)
	if err != nil {
		return a, nil, err
	}
	value := os.Getenv("GITHUB_REPOSITORY")
	if value == "" {
		return origin, noOrigin, nil
	}
	a, unknown = onServer("GITHUB_REPOSITORY with GITHUB_SERVER_URL", cmp.Or(os.Getenv("GITHUB_SERVER_URL"), github), value)
	if unknown == nil && noOrigin == nil && !same(a, origin) {
		return schema.Address{}, fmt.Errorf("GITHUB_REPOSITORY names %s and the remote origin %s: %s", a, origin,
			flags.give("run the command without GITHUB_REPOSITORY, or set the remote: git remote set-url origin <address>")), nil
	}
	return a, unknown, nil
}

// origin is the address of the remote origin, without a user and a password that an address of a layer cannot have.
func (c *resolver) origin(ctx context.Context, top string, flags Flags) (a schema.Address, unknown, err error) {
	all, err := c.git.origin(ctx, top)
	if err != nil {
		return a, nil, err
	}
	how := flags.give("set GITHUB_REPOSITORY or the remote origin")
	switch {
	case len(all) == 0:
		return a, errors.New("the address of this repository is not known: " + how), nil
	case len(all) > 1:
		return a, errors.New("the remote origin has more than one address: " + how), nil
	}
	text := all[0]
	if scheme, rest, ok := strings.Cut(text, "://"); ok {
		authority, path, _ := strings.Cut(rest, "/")
		if i := strings.LastIndex(authority, "@"); i >= 0 && (scheme == "https" || strings.Contains(authority[:i], ":")) {
			text = scheme + "://" + authority[i+1:] + "/" + path
		}
	}
	if a, err = schema.ParseRemote(text, schema.Address{}); err != nil {
		return a, fmt.Errorf("the address of the remote origin cannot be used (%w): %s", err, how), nil
	}
	return a, nil, nil
}

// hierarchyOf reads the hierarchy.yaml of a level. One that is absent is that of the top of a tree. One that is a link, or
// that stands behind something else than a folder, is not absent: nobody can say what is above.
func hierarchyOf(level Level, name string) (*schema.Hierarchy, error) {
	text, ok := level.Files[schema.HierarchyFile]
	if ok {
		h, err := schema.ParseHierarchy(schema.HierarchyFile, text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return h, nil
	}
	for _, o := range level.Odd {
		if o.Path == schema.HierarchyFile || isBelow(schema.HierarchyFile, o.Path) {
			return nil, fmt.Errorf("%s: %s: %s", name, o.Path, o.message())
		}
	}
	return &schema.Hierarchy{}, nil
}

// missing are the paths of the index that the check would read, or call a problem, and that it did not find in the working
// tree: a sparse checkout leaves files out, and one may have been deleted. Without them the check would pass for less than
// the repository holds. What stands behind a link, or behind what cannot be read, is a problem already.
func missing(own Level, index string) []string {
	seen, hidden := map[string]bool{}, map[string]bool{}
	for path := range own.Files {
		seen[path] = true
	}
	for _, o := range own.Odd {
		seen[o.Path] = o.What != EmptyFolder && o.What != Folder
		hidden[o.Path] = o.What == Link || o.What == Unreadable
	}
	var gone []string
	for entry := range strings.SplitSeq(index, "\x00") {
		about, path, ok := strings.Cut(entry, "\t")
		if !ok || seen[path] {
			continue
		}
		seen[path] = true // a conflict has a path up to three times
		at := path
		for at != "." && !hidden[at] {
			at = filepath.Dir(at)
		}
		if at != "." {
			continue
		}
		odd := Odd{Path: path, What: PlainFile}
		switch mode, _, _ := strings.Cut(about, " "); mode {
		case "160000":
			odd.What = Submodule
		case "120000":
			odd.What = Link
		}
		if odd.What == PlainFile && isRead(path) || len(checkOdd([]Level{{Odd: []Odd{odd}}})) > 0 {
			gone = append(gone, path)
		}
	}
	return gone
}

// above reads the layers above a repository, and returns the whole chain from the top down.
func (c *resolver) above(ctx context.Context, own Level, h *schema.Hierarchy) ([]Level, []*schema.Hierarchy, error) {
	chain, hierarchies := []Level{own}, []*schema.Hierarchy{h} // from the bottom up
	for h.Parent != nil {
		next := *h.Parent
		if n := slices.IndexFunc(chain, func(l Level) bool { return same(l.Addr, next) }); n >= 0 {
			ring := append(slices.Clone(chain[n:]), Level{Name: chain[n].Name, Addr: chain[n].Addr})
			slices.Reverse(ring)
			nameApart(ring)
			var names []string
			for _, l := range ring {
				names = append(names, l.Name)
			}
			return nil, nil, fmt.Errorf("the parents make a ring: %s", strings.Join(names, " > "))
		}
		if len(chain) == mostLevels {
			return nil, nil, fmt.Errorf("the chain has more than %d repositories: it goes from %s up to %s and may go on", mostLevels, own.Addr, next)
		}
		level, err := c.source.Read(ctx, next, "")
		if err != nil {
			return nil, nil, err
		}
		level.Name, level.Addr = next.Name(), next
		if h, err = hierarchyOf(level, next.String()); err != nil {
			return nil, nil, err
		}
		chain, hierarchies = append(chain, level), append(hierarchies, h)
	}
	slices.Reverse(chain)
	slices.Reverse(hierarchies)
	return chain, hierarchies, nil
}

// nameApart gives each level whose name another repository of the chain has the name <host>/<path>.
func nameApart(chain []Level) {
	apart := make([]string, len(chain))
	for n, l := range chain {
		apart[n] = l.Name
		for _, other := range chain {
			if other.Name == l.Name && !same(other.Addr, l.Addr) && l.Addr != (schema.Address{}) {
				apart[n] = hostAndPath(l.Addr)
			}
		}
	}
	for n := range chain {
		chain[n].Name = apart[n]
	}
}

// repository is the last segment of the repository's address, by which a scope names it.
func (l Level) repository() string {
	if l.Addr == (schema.Address{}) {
		return l.Name
	}
	return l.Addr.Name()
}
