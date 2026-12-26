package layers

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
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
	pinned     map[string]map[string]string // the pins of each commit
	fails      map[string]bool              // the commits that cannot be read
}

type member struct {
	parent   string
	children []string
	joining  []string
	left     []string
	loose    []string // addresses under children:, beside the submodules
	more     texts
	pins     map[string]string // the commit of each submodule
}

func newPlay(t *testing.T, submodules bool, repositories map[string]*member) *play {
	p := &play{tree: &tree{t: t, repos: map[string]map[string]string{}, at: map[string]map[string]string{}}, submodules: submodules,
		day: "2026-12-25", until: "2026-12-31", now: repositories, head: map[string]string{}, pinned: map[string]map[string]string{}, fails: map[string]bool{}}
	for _, r := range repositories {
		r.pins = map[string]string{}
	}
	for range repositories { // until the pins of the pins are those of the heads
		for _, name := range sortedKeys(repositories) {
			clear(repositories[name].pins)
			p.change(name, func(*member) {})
		}
	}
	return p
}

// change makes a commit of a repository on its default branch.
func (p *play) change(name string, how func(*member)) {
	r := p.now[name]
	how(r)
	own := p.files(r)
	commit := ""
	for c, texts := range p.at { // a commit that changes nothing is none
		if maps.Equal(texts, own) && maps.Equal(p.pinned[c], r.pins) && c[:20] == p.of(name) {
			commit = c
		}
	}
	if commit == "" {
		commit = p.of(name) + fmt.Sprintf("%020x", len(p.at)+1)
	}
	p.repos[hub+name], p.at[commit], p.head[name], p.pinned[commit] = own, own, commit, maps.Clone(r.pins)
}

// of begins each commit of a repository.
func (p *play) of(name string) string { return fmt.Sprintf("%020x", name)[:20] }

// files are those of a repository. A child that is new is pinned at its head.
func (p *play) files(r *member) texts {
	own := maps.Clone(r.more)
	if own == nil {
		own = texts{}
	}
	above, listed := "", []string(nil)
	for _, child := range r.children {
		if p.submodules {
			own[gitmodules] += submodule(child, child, "../"+child)
			if r.pins[child] == "" {
				r.pins[child] = p.head[child]
			}
		} else {
			listed = append(listed, hub+child)
		}
	}
	listed = append(listed, r.loose...)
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
	for i, child := range r.left {
		if i == 0 {
			own[up] += "left:\n"
		}
		own[up] += "- " + hub + child + "\n"
	}
	return own
}

// trial is the check of a change that is not on the default branch yet, and of nothing with how nil.
func (p *play) trial(name string, how func(*member)) (*Result, error) {
	p.t.Helper()
	r := *p.now[name]
	r.pins = maps.Clone(r.pins)
	how(&r)
	return p.checkOf(name, &r)
}

func (p *play) Read(ctx context.Context, a schema.Address, commit string) (Level, error) {
	l, err := p.tree.Read(ctx, a, commit)
	if commit == "" {
		l.At = p.head[a.Name()]
	}
	if p.fails[l.At] {
		return Level{}, fmt.Errorf("%s: it cannot be read", a)
	}
	l.Pins = p.pinned[l.At]
	return l, err
}

// check is the check of a repository's working tree with the arguments that its hook has.
func (p *play) check(name string) (*Result, error) {
	p.t.Helper()
	return p.checkOf(name, p.now[name])
}

func (p *play) checkOf(name string, r *member) (*Result, error) {
	p.t.Helper()
	p.asked = nil
	o := options(p.tree, checkout(p.t, hub+name, p.files(r)))
	o.Source, o.Now, o.Children = p, noon(p.day), true
	if r.parent != "" {
		o.Parent = new("org/" + r.parent)
	}
	if p.submodules {
		for path, commit := range r.pins {
			if strings.Contains(p.files(r)[gitmodules], "path = "+path+"\n") {
				pin(p.t, o.Dir, path, commit)
			}
		}
	}
	return Resolve(p.t.Context(), o)
}

// exits asks for the exit code of the check of a repository.
func (p *play) exits(want int, names ...string) {
	p.t.Helper()
	for _, name := range names {
		r, err := p.check(name)
		if err != nil && want != 2 {
			p.t.Fatalf("%s: %v", name, err)
		}
		code := 0
		if err != nil {
			code = 2
		}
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
