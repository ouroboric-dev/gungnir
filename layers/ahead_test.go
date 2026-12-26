package layers

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
)

// crowd is a Source that counts its calls. With gather, each call but the first waits until that many are there.
type crowd struct {
	Source
	gather int

	mu          sync.Mutex
	calls       []string
	inside, top int
	alone       bool // one waited for the others in vain
	full        chan struct{}
}

func (s *crowd) Read(ctx context.Context, a schema.Address, commit string) (Level, error) {
	s.mu.Lock()
	s.calls = append(s.calls, strings.TrimSuffix(a.String()+"@"+commit, "@"))
	s.inside++
	s.top = max(s.top, s.inside)
	if s.gather > 0 && s.inside == s.gather {
		close(s.full)
		s.gather = 0
	}
	waits := s.full
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inside--
		s.mu.Unlock()
	}()
	if waits != nil {
		select {
		case <-waits:
		case <-time.After(10 * time.Second):
			s.mu.Lock()
			s.alone = true
			s.mu.Unlock()
		case <-ctx.Done():
			return Level{}, ctx.Err()
		}
	}
	time.Sleep(time.Duration(rand.IntN(300)) * time.Microsecond) // so that they end in another order
	return s.Source.Read(ctx, a, commit)
}

// checks runs a check, with all reads one after another or not.
func checks(t *testing.T, o Options, ahead int) (*Result, *crowd, error) {
	t.Helper()
	s := &crowd{Source: o.Source}
	o.Source = s
	c := newResolver(o)
	c.mostAhead = ahead
	r, err := c.run(t.Context(), o)
	slices.Sort(s.calls)
	return r, s, err
}

func TestReadsSideBySide(t *testing.T) {
	// One layer lists 30: seven are read ahead at a time, and never more.
	s := &tree{t: t, repos: map[string]map[string]string{hub + "top": {up: parent("", flock("a", 30)...)}}}
	for _, a := range flock("a", 30) {
		s.repos[a] = texts{up: parent(hub + "top")}
	}
	o := s.below("top")
	source := &crowd{Source: s, gather: readsAhead, full: make(chan struct{})}
	o.Source = source
	expect(t, resolved(t, o).Problems)
	if source.top != readsAhead || source.alone {
		t.Errorf("%d at a time", source.top)
	}
	// Without the tree below they go one after another, since a walk for a scope may end at any time.
	s.repos[hub+"top"]["standards/a.md"], s.repos[hub+"top"]["standards/"+exceptions] = "## OU-AA-01 (MUST) x\n", scopedTo("OU-AA-01", "zz")
	if _, source, _ := checks(t, s.from("top"), readsAhead); source.top != 1 || len(source.calls) != 30 {
		t.Errorf("%d at a time, %d calls", source.top, len(source.calls))
	}
}

func TestPinsSideBySide(t *testing.T) {
	// top > a0 to a5 > one below each. The commits that the index and the default branch pin are no heads.
	members := map[string]*member{"top": {}}
	for n := range 6 {
		a, b := fmt.Sprintf("a%d", n), fmt.Sprintf("b%d", n)
		members["top"].children = append(members["top"].children, a)
		members[a], members[b] = &member{parent: "top", children: []string{b}}, &member{parent: a}
	}
	p := newPlay(t, true, members)
	for name, r := range members {
		if name != "top" {
			p.change(name, func(*member) { r.more = texts{"standards/m.md": "x"} })
		}
	}
	at := map[string]int{}
	var mu sync.Mutex
	var pins int
	full, pinsFull := make(chan struct{}), make(chan struct{})
	source := func(ctx context.Context, a schema.Address, commit string) (Level, error) {
		if commit != "" { // the six of the index first, and then the six that they pin
			kind := a.Name()[:1]
			mu.Lock()
			at[kind]++
			wait := map[string]chan struct{}{"a": full, "b": pinsFull}[kind]
			if at[kind] == 6 {
				close(wait)
				pins++
			}
			mu.Unlock()
			select {
			case <-wait:
			case <-time.After(10 * time.Second):
				t.Errorf("%s waited for the others in vain", a)
			}
		}
		return p.Read(ctx, a, commit)
	}
	o := options(p.tree, checkout(t, hub+"top", p.files(members["top"])))
	for path, commit := range members["top"].pins {
		pin(t, o.Dir, path, commit)
	}
	o.Children, o.Source = true, readsWith(source)
	r, err := Resolve(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, r.Problems)
	if pins != 2 {
		t.Errorf("%v", at)
	}
}

type readsWith func(ctx context.Context, a schema.Address, commit string) (Level, error)

func (f readsWith) Read(ctx context.Context, a schema.Address, commit string) (Level, error) {
	return f(ctx, a, commit)
}

// What the check says does not depend on how many are read at a time, nor which repositories it asks for.
func TestTheSameSideBySide(t *testing.T) {
	bad := func() *tree { // everything that a walk can come to
		s := theWindow(t, "2026-12-31")
		s.repos[hub+"top"][up] = parent("", hub+"mid", hub+"b", hub+"nobody")
		s.repos[hub+"b"] = texts{up: parent(hub+"mid", hub+"leaf", "https://evil.example/x", hub+"side", "https://GitHub.com/Org/Wrong.git", hub+"top", hub+"b"), "standards/m.md": "## MM-01 (MUST) x\n"}
		s.repos[hub+"wrong"] = texts{up: "version: 2\n"}
		s.repos[hub+"under"][gitmodules] = "[submodule\n"
		return s
	}
	scope := func() Options { // the check from mid looks for side among all that is below top, until b lists it
		s := bad()
		s.repos[hub+"top"]["standards/a.md"], s.repos[hub+"top"]["standards/"+exceptions] = "## OU-AA-01 (MUST) x\n", scopedTo("OU-AA-01", "side")
		return s.below("mid")
	}
	gone := deep(t)
	gone.change("mid", func(r *member) { r.children = []string{"two"} })
	gone.change("two", func(r *member) { r.parent = "" })
	fails := deep(t)
	old := fails.head["mid"]
	fails.change("mid", func(r *member) { r.more = texts{"standards/m.md": "x"} })
	fails.fails[old] = true
	ofPlay := func(p *play) func() Options {
		return func() Options {
			o := options(p.tree, checkout(t, hub+"top", p.files(p.now["top"])))
			for path, commit := range p.now["top"].pins {
				pin(t, o.Dir, path, commit)
			}
			o.Children, o.Source = true, p
			return o
		}
	}
	for name, options := range map[string]func() Options{
		"a good tree": func() Options { return deepTree(t).below("top") }, "a bad one": func() Options { return bad().below("top") }, "from its middle": func() Options { return bad().below("mid") },
		"a scope above it": scope,
		"one that is gone": ofPlay(gone), "a commit that cannot be read": ofPlay(fails),
	} {
		o := options()
		want, serial, wantErr := checks(t, o, 0)
		if serial.top != 1 {
			t.Fatalf("%s: %d at a time, error %v, problems %v", name, serial.top, wantErr, want)
		}
		for range 5 {
			got, side, err := checks(t, o, readsAhead)
			if fmt.Sprint(noted(got.Problems)) != fmt.Sprint(noted(want.Problems)) || fmt.Sprint(err) != fmt.Sprint(wantErr) || names(got.Below) != names(want.Below) || names(got.Chain) != names(want.Chain) {
				t.Errorf("%s: %q, %v\nwant %q, %v", name, noted(got.Problems), err, noted(want.Problems), wantErr)
			}
			if !slices.Equal(side.calls, serial.calls) {
				t.Errorf("%s: asked for %q\nwant %q", name, side.calls, serial.calls)
			}
		}
	}
}

func TestNoReadIsLeftBehind(t *testing.T) {
	h := serve(t)
	home, config := os.Getenv("HOME"), os.Getenv("GIT_CONFIG_GLOBAL")
	var all []string
	for n := range 5 {
		name := fmt.Sprintf("a%d", n)
		h.commit(t, name, files(texts{up: parent(h.address(t, "top").String()), lintConfig: hooked("[]")}))
		all = append(all, h.address(t, name).String())
	}
	dir := checkout(t, h.address(t, "top").String(), texts{up: parent("", all...)})
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	h.hangs.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for range 5 {
			<-h.hung
		}
		cancel()
	}()
	start := time.Now()
	if r, err := Resolve(ctx, Options{Dir: dir, Children: true}); r != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("result %+v, error %v", r, err)
	}
	if time.Since(start) > 30*time.Second { // one after another, each ends at its limit of a minute
		t.Errorf("it took %s", time.Since(start))
	}
	// Resolve waits for each of them, so its folder is gone too.
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
	for range 5 {
		select {
		case <-h.left:
		case <-time.After(20 * time.Second):
			t.Fatal("a child of git still runs")
		}
	}
}

func TestTheTimeOfReadsSideBySide(t *testing.T) {
	// The time ends for all of them at once, and it is the limit that is named, not one of the repositories.
	s := &tree{t: t, repos: map[string]map[string]string{hub + "top": {up: parent("", flock("a", 20)...)}}}
	o := s.below("top")
	o.Source = readsWith(func(ctx context.Context, _ schema.Address, _ string) (Level, error) {
		<-ctx.Done()
		return Level{}, ctx.Err()
	})
	c := newResolver(o)
	c.walkLimit = 300 * time.Millisecond
	if _, err := c.run(t.Context(), o); err == nil || err.Error() != "cannot check the tree below top: the rest, after 300ms" {
		t.Errorf("error %v", err)
	}
}

func TestAReadThatNobodyComesTo(t *testing.T) {
	c := newResolver(Options{Source: readsWith(func(ctx context.Context, _ schema.Address, _ string) (Level, error) {
		<-ctx.Done()
		return Level{}, ctx.Err()
	})})
	c.below, c.walkEnd = true, time.Now().Add(20*time.Second)
	c.openAhead(t.Context())
	a := parse(t, hub+"a")
	if !c.start(a, "") || !c.start(a, "") || len(c.ahead.reads) != 1 {
		t.Fatalf("%d reads", len(c.ahead.reads))
	}
	start := time.Now()
	if c.closeAhead(); time.Since(start) > 10*time.Second {
		t.Errorf("it took %s", time.Since(start))
	}

	// The clock of the reads may end a moment before that of the check, which has to see that it is late.
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.fetch(ctx, a, ""); err == nil || ctx.Err() == nil {
		t.Errorf("error %v, and of the check %v", err, ctx.Err())
	}
}
