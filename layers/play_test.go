package layers

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/ouroboric-dev/gungnir/schema"
)

// play is a tree of repositories of github.com/org that change step by step. Each change is a commit.
type play struct {
	*tree
	submodules bool // the lists are those of .gitmodules, and the index pins a commit of each
	day        string
	until      string // of each entry in joining
	now        map[string]*member
	head       map[string]string
}

type member struct {
	parent   string
	children []string
	joining  []string
	more     texts
	pins     map[string]string // the commit of each submodule
}

func newPlay(t *testing.T, submodules bool, repositories map[string]*member) *play {
	p := &play{tree: &tree{t: t, repos: map[string]map[string]string{}, at: map[string]map[string]string{}}, submodules: submodules,
		day: "2026-12-25", until: "2026-12-31", now: repositories, head: map[string]string{}}
	for _, name := range sortedKeys(repositories) {
		p.change(name, func(*member) {})
	}
	for _, r := range repositories {
		r.pins = map[string]string{}
		for _, child := range r.children {
			r.pins[child] = p.head[child]
		}
	}
	return p
}

// change makes a commit of a repository. A child that is new is pinned at its head.
func (p *play) change(name string, how func(*member)) {
	r := p.now[name]
	how(r)
	own := maps.Clone(r.more)
	if own == nil {
		own = texts{}
	}
	above, listed := "", []string(nil)
	for _, child := range r.children {
		if p.submodules {
			own[gitmodules] += submodule(child, child, "../"+child)
			if r.pins != nil && r.pins[child] == "" {
				r.pins[child] = p.head[child]
			}
		} else {
			listed = append(listed, hub+child)
		}
	}
	if own[lintConfig] = "no file"; r.parent != "" {
		above = hub + r.parent
		own[lintConfig] = hooked("[--parent, org/" + r.parent + "]")
	}
	own[up] = parent(above, listed...)
	if len(r.joining) > 0 {
		var all []string
		for _, child := range r.joining {
			all = append(all, hub+child)
		}
		own[up] += joining(p.until, all...)
	}
	commit := fmt.Sprintf("%040x", len(p.at)+1)
	p.repos[hub+name], p.at[commit], p.head[name] = own, own, commit
}

func (p *play) Read(ctx context.Context, a schema.Address, commit string) (Level, error) {
	l, err := p.tree.Read(ctx, a, commit)
	if commit == "" {
		l.At = p.head[a.Name()]
	}
	return l, err
}

// check is the check of a repository's working tree with the arguments that its hook has.
func (p *play) check(name string) (*Result, error) {
	p.t.Helper()
	r := p.now[name]
	o := options(p.tree, checkout(p.t, hub+name, p.repos[hub+name]))
	o.Source, o.Now, o.Children = p, noon(p.day), true
	if r.parent != "" {
		o.Parent = new("org/" + r.parent)
	}
	if p.submodules {
		for _, child := range r.children {
			pin(p.t, o.Dir, child, r.pins[child])
		}
	}
	return Resolve(p.t.Context(), o)
}

// exits asks for the exit code of the check of a repository.
func (p *play) exits(want int, names ...string) {
	p.t.Helper()
	for _, name := range names {
		r, err := p.check(name)
		if err != nil {
			p.t.Fatalf("%s: %v", name, err)
		}
		code := 0
		if slices.ContainsFunc(r.Problems, func(p Problem) bool { return !p.Warning }) {
			code = 1
		}
		if code != want {
			p.t.Errorf("%s exits %d: %q", name, code, noted(r.Problems))
		}
	}
}

// bothWays plays with children: and with submodules.
func bothWays(t *testing.T, how func(t *testing.T, submodules bool)) {
	for name, submodules := range map[string]bool{"children": false, "submodules": true} {
		t.Run(name, func(t *testing.T) { how(t, submodules) })
	}
}
