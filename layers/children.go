package layers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// child is a repository that a layer lists.
type child struct {
	name string
	addr schema.Address // the zero value for a relative one in a repository whose own address is not known
	key  string         // of the address

	where   string // the file that lists it
	modules []module
}

// module is a submodule: its name, and the path at which the index holds its commit.
type module struct{ name, path string }

// mostChildren is how many repositories one layer lists, those below standards/ too.
const mostChildren = 1000

var errTooMany = errors.New("lists more than 1,000 repositories")

func lists(children []child, a schema.Address) bool {
	k := key(a)
	return k != "" && slices.ContainsFunc(children, func(c child) bool { return c.key == k })
}

// key is one text for all addresses that are the same, and "" for one that is not known, which is the same as none.
func key(a schema.Address) string {
	if a == (schema.Address{}) {
		return ""
	}
	_, _, host, path := split(a)
	if decoded, err := url.PathUnescape(path); err == nil {
		path = decoded
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	if host = lower(host); host == "github.com" {
		path = lower(path)
	}
	return host + "/" + path
}

// lower lowers A to Z alone, as Address.Same does.
func lower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// same is Address.Same, but the port that a scheme has anyway does not count.
func same(a, b schema.Address) bool { return withoutPort(a).Same(withoutPort(b)) }

func withoutPort(a schema.Address) schema.Address {
	scheme, user, host, path := split(a)
	if short, err := schema.ParseAddress(scheme + "://" + user + host + "/" + path); err == nil && strings.Contains(a.String(), "://") {
		return short
	}
	return a
}

// children are the repositories that a level lists: each submodule that is not below standards/, and each entry of
// children:. A submodule that cannot be one of them is a problem, wherever it stands.
func (c *resolver) children(ctx context.Context, level Level, h *schema.Hierarchy) ([]child, []Problem, error) {
	var children []child
	var problems []Problem
	at := map[string]int{} // the place of each among the children
	add := func(a schema.Address, name, where string, modules ...module) {
		k := key(a)
		if n, ok := at[k]; ok && k != "" {
			children[n].modules = append(children[n].modules, modules...)
		} else {
			at[k] = len(children)
			children = append(children, child{name, a, k, where, modules})
		}
	}
	say := func(format string, args ...any) {
		problems = append(problems, Problem{Level: level.Name, Where: gitmodules, Message: fmt.Sprintf(format, args...)})
	}
	submodules, err := c.git.submodules(ctx, level.Files[gitmodules])
	if e := (*gitError)(nil); errors.As(err, &e) && strings.HasPrefix(e.line, "bad config") {
		say("does not parse: %s", strings.TrimSuffix(e.line, " in standard input"))
	} else if err != nil {
		return nil, nil, err
	}
	if len(submodules)+len(h.Children) > mostChildren {
		return nil, nil, errTooMany
	}
	holder := map[string]string{} // the submodule at each path
	for _, name := range sortedKeys(submodules) {
		if name == "" {
			say("holds a submodule with no name")
			continue
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		values, bad := submodules[name], false
		wrong := func(format string, args ...any) {
			bad = true
			say(`submodule "%s": `+format, append([]any{cut(name)}, args...)...)
		}
		for _, key := range []string{"path", "url"} {
			switch what := map[string]string{"path": "path", "url": "address"}[key]; {
			case len(values[key]) > 1: // which one counts differs between the readers of git itself
				wrong("has two values for %s", key)
			case len(values[key]) == 0 || values[key][0] == "":
				wrong("has no %s", what)
			}
		}
		if bad {
			continue
		}
		at := path.Clean(values["path"][0])
		if leadsUp(strings.ReplaceAll(name, `\`, "/")) {
			wrong("git does not take its name")
		}
		if leadsUp(values["path"][0]) || path.IsAbs(at) || at == "." || strings.HasPrefix(at, "-") {
			wrong("git does not take its path")
		} else if first, ok := holder[at]; ok {
			wrong(`has the path of submodule "%s"`, cut(first))
		} else {
			holder[at] = name
		}
		a, childName, err := childAddress(strings.Clone(values["url"][0]), level.Addr) // not to keep all that git printed
		if err != nil {
			wrong("%s", err)
		} else if !isBelow(at, standards) {
			add(a, childName, gitmodules, module{strings.Clone(name), strings.Clone(at)})
		}
	}
	for _, a := range h.Children {
		add(a, a.Name(), schema.HierarchyFile)
	}
	return children, problems, nil
}

// leadsUp reports whether a path has a "..", which git allows in no name and no path of a submodule.
func leadsUp(p string) bool { return slices.Contains(strings.Split(p, "/"), "..") }

// cut shortens a name that a message repeats.
func cut(name string) string { return cutAt(name, 100) }

func cutAt(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most]) + "…"
	}
	return text
}

// few holds the first ten of a list, which a repository may make as long as it likes, and how long it is.
type few struct {
	first []string
	count int
}

func (f *few) add(text string) { f.addAll(few{[]string{cutAt(text, 1000)}, 1}) }

func (f *few) addAll(more few) {
	f.first = append(f.first, more.first[:min(len(more.first), 10-len(f.first))]...)
	f.count += more.count
}

func (f few) String() string {
	text := strings.Join(f.first, ", ")
	if more := f.count - len(f.first); more > 0 {
		text += fmt.Sprintf(", and %d more", more)
	}
	return text
}

// childAddress reads the address of a submodule in the repository at base. Where base is not known, a relative address
// gives a name alone.
func childAddress(text string, base schema.Address) (schema.Address, string, error) {
	if base == (schema.Address{}) && (strings.HasPrefix(text, "./") || strings.HasPrefix(text, "../")) {
		somewhere, err := schema.ParseAddress("https://none.invalid/" + strings.Repeat("x/", strings.Count(text, "../")) + "x")
		if err != nil {
			return somewhere, "", err
		}
		a, err := schema.ParseRemote(text, somewhere)
		if err != nil {
			return a, "", err
		}
		return schema.Address{}, a.Name(), nil
	}
	a, err := schema.ParseRemote(text, base)
	if err != nil {
		return a, "", err
	}
	return a, a.Name(), nil
}

// submodules reads a .gitmodules as git does: the values of each key, by the name of the submodule. The name is "" for a
// section that has none.
func (s *gitSource) submodules(ctx context.Context, text []byte) (map[string]map[string][]string, error) {
	all := map[string]map[string][]string{}
	if len(text) == 0 {
		return all, nil
	}
	// At / there is no repository whose own config git would read first.
	out, err := s.git(ctx, call{dir: "/", in: string(text), most: 2 * mostBytes}, "config", "--file", "-", "-z", "--list")
	if err != nil {
		return nil, err
	}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		rest, ok := strings.CutPrefix(key, "submodule.")
		if !ok {
			continue
		}
		name := ""
		if i := strings.LastIndex(rest, "."); i >= 0 {
			name, rest = rest[:i], rest[i+1:]
		}
		if all[name] == nil {
			all[name] = map[string][]string{}
		}
		all[name][rest] = append(all[name][rest], value)
	}
	return all, nil
}

// split takes an address apart as it is written: <scheme>://[<user>@]<host>/<path>, or git@<host>:<path>, whose path is
// returned as it would stand in an address. The host has no port when it is the one that the scheme has anyway.
func split(a schema.Address) (scheme, user, host, path string) {
	scheme, rest, ok := strings.Cut(a.String(), "://")
	if !ok {
		rest = strings.TrimPrefix(a.String(), "git@")
		host, path, _ = strings.Cut(rest, ":")
		return "ssh", "git@", host, (&url.URL{Path: strings.TrimPrefix(path, "/")}).EscapedPath()
	}
	host, path, _ = strings.Cut(rest, "/")
	if i := strings.Index(host, "@"); i >= 0 {
		user, host = host[:i+1], host[i+1:]
	}
	return scheme, user, strings.TrimSuffix(host, map[string]string{"https": ":443", "ssh": ":22"}[scheme]), path
}

// hostAndPath is what names a repository, without how it is reached.
func hostAndPath(a schema.Address) string {
	_, _, host, path := split(a)
	return host + "/" + strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
}

// asChild is the address to write under children:. It is one over https, but for an ssh host with a port, which says
// nothing of where that host serves https. It ends in .git, since some hosts redirect the address without it.
func asChild(a schema.Address) string {
	scheme, user, host, _ := split(a)
	if scheme == "https" || !strings.Contains(host, ":") {
		scheme, user = "https", ""
	}
	return scheme + "://" + user + hostAndPath(a) + ".git"
}
