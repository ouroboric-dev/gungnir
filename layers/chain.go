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
	Dir      string  // any folder of the repository; "" is the current one
	Repo     *string // the <owner>/<repository> that is checked
	Parent   *string // the one that must be its parent
	Source   Source  // nil is git
	Now      time.Time
	Children bool  // check every repository below too, and the commits of the index
	Flags    Flags // the zero value is that of the command layers
}

// Flags are the names by which the messages call the options. A program that has no such option as Repo leaves it
// empty, and the messages do not ask for it.
type Flags struct{ Repo, Parent, Children string }

// give is the request for the name of the repository, before what else would help.
func (f Flags) give(or string) string {
	if f.Repo == "" {
		return or
	}
	return "give " + f.Repo + " <owner>/<repository>, or " + or
}

// Result is a chain that was read, and what the check found in it.
type Result struct {
	Below    []Level // with Children, the repositories below that could be read, each after the one that lists it
	Chain    []Level // the last one is the working tree
	Rules    []Rule  // in the order of the chain
	Data     Merged
	Problems []Problem
}

// Resolve reads the chain of a repository and checks it. With a scope that could not be checked, both are there: the
// error is printed beside the problems, and the exit code is 1 with a problem, else 2. With any other error the Result
// is nil and the exit code 2. Each line of an error is safe to print.
func Resolve(ctx context.Context, o Options) (*Result, error) {
	return newResolver(o).run(ctx, o)
}

func newResolver(o Options) *resolver {
	c := &resolver{git: newGitSource(), source: o.Source, walkLimit: 10 * time.Minute, mostKept: 64 << 20, mostAhead: readsAhead, known: map[string]*node{}, commits: map[string]*node{}, asked: map[string]answer{}}
	if c.source == nil {
		c.source = c.git
	}
	return c
}

func (c *resolver) run(ctx context.Context, o Options) (*Result, error) {
	defer c.closeAhead()
	r, unsure, err := c.resolve(ctx, o)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil:
		text := errors.New(onOneLine(err.Error()))
		if IsUsage(err) {
			return nil, badUsage{text}
		}
		return nil, text
	}
	return r, unsure
}

// badUsage is an error about what the caller gave, and not about a repository.
type badUsage struct{ error }

func (b badUsage) Unwrap() error { return b.error }

// IsUsage reports whether an error of Resolve is bad usage: an option of the wrong form, or a folder that is none or that is
// in no repository. A command then prints its usage too.
func IsUsage(err error) bool {
	var b badUsage
	return errors.As(err, &b)
}

type resolver struct {
	git    *gitSource       // for the repository that is checked, and to read a .gitmodules
	source Source           // of the layers
	known  map[string]*node // what was read, by the key of its address

	commits map[string]*node // the lists of a repository at a commit that is pinned, by <key>@<commit>

	walkLimit time.Duration // of all the walks of one check together
	walkEnd   time.Time     // is set by the first one

	ahead     *ahead // with Children, from the first walk on
	mostAhead int    // the reads that it may hold; with 0 there are none

	checked  int                 // the place in a chain of the repository that is checked
	below    bool                // the tree below it is checked too
	pins     map[string][]string // the commits of each of its submodules, by the path
	kept     int                 // the bytes of the files that are kept of the tree below
	mostKept int                 // the limit of that
	asked    map[string]answer   // of lookBelow
}

// resolve is Resolve, with the error of a scope beside any other.
func (c *resolver) resolve(ctx context.Context, o Options) (r *Result, unsure, err error) {
	var unknown error // why the address of the repository is not known
	flags := o.Flags
	if flags == (Flags{}) {
		flags = Flags{Repo: "--repo", Parent: "--parent", Children: "--children"}
	}
	var repo, wanted schema.Address
	if o.Repo != nil {
		if repo, err = onServer(flags.Repo, github, *o.Repo); err != nil {
			return nil, nil, badUsage{err}
		}
	}
	if o.Parent != nil {
		if wanted, err = onServer(flags.Parent, github, *o.Parent); err != nil {
			return nil, nil, badUsage{err}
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
	indexes, err := c.git.tracked(ctx, top, nearTop()...)
	if err != nil {
		return nil, nil, err
	}
	places := make([]map[Odd]string, len(indexes))
	for n, index := range indexes {
		var files []string
		files, places[n] = missing(own, index.text)
		if err := index.notThere(own.Name, files); err != nil {
			return nil, nil, err
		}
	}
	if o.Children && unknown != nil {
		return nil, nil, fmt.Errorf("%s: %w", cmp.Or(flags.Children, "the repositories below"), unknown)
	}
	if hierarchy.Parent != nil && unknown != nil {
		return nil, nil, unknown
	}
	chain, hierarchies, err := c.above(ctx, own, hierarchy)
	if err != nil {
		return nil, nil, err
	}
	for n, index := range indexes { // which places matter depends on the data of the layers above
		if err := index.notThere(own.Name, problemsAmong(places[n], chain[:len(chain)-1])); err != nil {
			return nil, nil, err
		}
	}
	nameApart(chain)

	line := make([]*node, len(chain))
	for n, level := range chain {
		line[n] = &node{level: level, hierarchy: hierarchies[n]}
		if line[n].children, line[n].bad, err = c.children(ctx, level, hierarchies[n]); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", level.Name, err)
		}
		line[n].findHoles()
		if k := key(level.Addr); k != "" {
			c.known[k] = line[n]
		}
	}
	checked := len(line) - 1
	c.checked, c.below = checked, o.Children
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	var tree []*node
	var closed []closedChild
	partly := false
	all := &report{said: map[Problem]int{}, doubted: map[string]bool{}}
	if o.Children {
		if err := c.readPins(ctx, top, line[checked]); err != nil {
			return nil, nil, err
		}
		line[checked].hook = readHook(line[checked].level)
		tree, closed, partly = c.readBelow(ctx, line, all)
	}

	name := line[checked].level.Name
	say := func(format string, args ...any) {
		all.add(Problem{Level: name, Where: schema.HierarchyFile, Message: fmt.Sprintf(format, args...)})
	}
	if o.Parent != nil && (hierarchy.Parent == nil || !same(*hierarchy.Parent, wanted)) {
		found := "none"
		if hierarchy.Parent != nil {
			found = hierarchy.Parent.String()
		}
		say("the parent is %s, and %s wants %s", found, flags.Parent, wanted)
	}
	if checked > 0 && !lists(line[checked-1].children, line[checked].level.Addr) {
		upper := line[checked-1].level.Name
		say(`names %s as its parent, and %s does not list %s: add the line "- %s" to children: in %s of %s, or add it there as a submodule`,
			upper, upper, name, asChild(line[checked].level.Addr), schema.HierarchyFile, upper)
	}
	if hierarchy.Parent != nil {
		found, err := c.checkOwners(ctx, top, name)
		if err != nil {
			return nil, nil, err
		}
		all.add(found...)
	}
	_, wrong := c.entries(line[checked], now)
	all.add(wrong...)
	found := c.check(ctx, line, now)
	all.addAll(window{}, found)
	r = &Result{Chain: levelsOf(line), Rules: found.rules, Data: found.data}
	if o.Children {
		r.Below = shown(c.checkBelow(ctx, line, tree, closed, now, all))
		c.checkGone(ctx, line, tree, partly, all)
	}
	r.Problems = all.problems()
	return r, all.err(), nil
}

// findings are what the check of one chain gives.
type findings struct {
	problems []Problem
	unsure   []string // what could not be checked
	rules    []Rule   // in the order of the chain
	data     Merged
}

// check checks the files of a chain from the top down. What stands after the checked repository is there because that one
// checks the tree below it.
func (c *resolver) check(ctx context.Context, line []*node, now time.Time) findings {
	chain := levelsOf(line)
	var f findings
	f.problems = checkOdd(chain)
	for _, n := range line {
		for _, p := range n.bad {
			p.Level = n.level.Name
			f.problems = append(f.problems, p)
		}
	}
	byID, found := checkRules(chain)
	f.problems = append(f.problems, found...)
	for _, rule := range byID {
		f.rules = append(f.rules, rule)
	}
	slices.SortFunc(f.rules, func(a, b Rule) int { return a.order - b.order })
	f.data, found = checkData(chain)
	f.problems = append(f.problems, found...)
	found, unsure := checkExceptions(chain, byID, c.checked, c.lookBelow(ctx, line), now)
	f.problems = append(f.problems, found...)
	if unsure != nil {
		f.unsure = strings.Split(unsure.Error(), "\n")
	}
	return f
}

func levelsOf(nodes []*node) []Level {
	var levels []Level
	for _, n := range nodes {
		levels = append(levels, n.level)
	}
	return levels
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
		return "", badUsage{fmt.Errorf("%s: %s", dir, reason(err))}
	}
	if !info.IsDir() {
		return "", badUsage{fmt.Errorf("%s: is not a folder", dir)}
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
			return "", badUsage{fmt.Errorf("%s: is in no git repository", dir)}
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

// missing are the paths of an index that the check did not find in the working tree: files, which it would read, and what
// may be a problem where it stands, with the path that shows it. A sparse checkout leaves files out, and one may have been
// deleted. Without them the check would pass for less than the repository holds. What stands behind a link, a name that is
// not read or what cannot be read is a problem already.
func missing(own Level, index string) (files []string, odd map[Odd]string) {
	found, odd := map[string]What{}, map[Odd]string{}
	for _, o := range own.Odd {
		found[o.Path] = o.What
	}
	seen := map[string]bool{}
	for entry := range strings.SplitSeq(index, "\x00") {
		about, path, ok := strings.Cut(entry, "\t")
		if _, read := own.Files[path]; !ok || read || seen[path] {
			continue
		}
		seen[path] = true // a conflict has a path up to three times
		what := PlainFile
		switch mode, _, _ := strings.Cut(about, " "); mode {
		case "160000":
			what = Submodule
		case "120000":
			what = Link
		}
		plain := what == PlainFile
		var here []Odd
		hidden := false
		for at := path; at != "."; at, what = filepath.Dir(at), Folder {
			if isNearTop(at) || sameName(at) == misplaced {
				what = OtherName
			}
			if there, ok := found[at]; ok {
				hidden = hidden || there == Link || there == Unreadable || there == OtherName
				if there != Folder && there != EmptyFolder || what == Folder || what == Submodule {
					continue // it is judged as it was found
				}
			}
			if at == path || what == OtherName || isRead(at) {
				here = append(here, Odd{Path: at, What: what})
			}
		}
		switch {
		case hidden:
		case plain && isRead(path):
			files = append(files, path)
		default:
			for _, o := range here {
				if odd[o] == "" {
					odd[o] = path
				}
			}
		}
	}
	return files, odd
}

// problemsAmong are the paths whose odd places are a problem at the bottom of a chain.
func problemsAmong(odd map[Odd]string, above []Level) []string {
	var chain []Level
	for _, l := range above {
		chain = append(chain, Level{Name: l.Name, Files: l.Files})
	}
	own, byPlace := Level{}, map[string]string{} // no other level has the name ""
	for o, path := range odd {
		own.Odd, byPlace[o.Path] = append(own.Odd, o), path
	}
	paths := map[string]bool{}
	for _, p := range checkOdd(append(chain, own)) {
		if p.Level == own.Name {
			paths[byPlace[p.Where]] = true
		}
	}
	return sortedKeys(paths)
}

// notThere is the error for what an index holds and the working tree does not.
func (l listing) notThere(name string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	in, help := "the index", "bring it back, or stage its removal"
	if l.hook {
		in = "the index that GIT_INDEX_FILE names"
	}
	if l.elsewhere {
		help = "bring it back, stage its removal, or unset GIT_INDEX_FILE"
	}
	if more := len(paths) - 1; more > 0 {
		help += fmt.Sprintf(" (and %d more)", more)
	}
	return fmt.Errorf("%s: %s: is in %s and not in the working tree: %s", name, paths[0], in, help)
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
