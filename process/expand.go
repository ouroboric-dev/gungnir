package process

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// expander expands the nodes of graph parts into flat nodes, writing the prompts they name into files and
// recording, for each flat node and each reviewer's session, the parts it comes from.
type expander struct {
	*reader
	files       map[string][]byte     // process pack path: bytes
	nodes       map[string]source     // flat node id: where it comes from
	keys        map[string]source     // reviewer session key: where it comes from
	designInput bool                  // an included graph has design_input
	params      []schema.ProcessParam // every parameter's value, by its path (spec §3.8)
	paramBy     map[string]string     // a recorded parameter's path: the parameter, for a refusal
}

func newExpander(req Request) *expander {
	return &expander{reader: newReader(req), files: map[string][]byte{}, nodes: map[string]source{}, keys: map[string]source{}, paramBy: map[string]string{}}
}

// scope maps each name a node of a part may read to the flat id it reads: the earlier nodes of its scope and of the
// scopes that enclose it, by their ids in the part; in an included graph, its inputs; and the outputs of the graphs
// the part includes, by their ids as the part writes them (spec §3.4).
type scope map[string]string

// flatID is the id a node of a part gets in the flat graph: its own when prefix is empty, else "<prefix>--<id>"
// (spec §3.6).
func flatID(prefix, id string) string {
	if prefix == "" {
		return id
	}
	return prefix + "--" + id
}

func agentOrLoop(n schema.Node) bool { return n.Kind == schema.KindAgent || n.Kind == schema.KindLoop }

// expand returns the flat nodes of one scope of f's graph part. sc holds what the first node may read, and grows
// with each node; a body sees the nodes before it and the node that holds it, as in schema 2. A graph's use adds
// the included graph's nodes in its place. at is the scope's path in the process record (flatPath), and rs the
// graph parameters that reach into the scope: each names a node of it, and ends at it or goes on into its body or,
// for a graph's use, into the included graph.
//
// A gate with no reruns re-runs the nearest agent or loop before it in its scope (schema 2). That must be a node of
// its own part: when an include's node comes between, the resolver names the part's node in reruns; when the part
// has none before the gate and the flat graph does, it refuses. With none at all, ParseGraph refuses.
func (x *expander) expand(f *frame, nodes []schema.PartNode, sc scope, at string, rs []reach) ([]schema.Node, error) {
	ids := map[string]bool{}
	for _, n := range nodes {
		if n.ID != "" {
			ids[n.ID] = true
		}
	}
	// A reach whose next id is no node of the scope may name a node of an include with no id, as if it were inline
	// (ruling P17): it goes on into that include, its path unchanged.
	through := map[int][]reach{}
	for _, r := range rs {
		if ids[r.path[0]] {
			continue
		}
		at, err := x.noIDInclude(f, nodes, r.path[0])
		if err != nil {
			return nil, err
		}
		if at < 0 {
			return nil, r.fail("%s has no node %s on that path: a path names nodes of the graph, of a body or of an include (by its id, or as if inline when it has none), by their ids", f.g, r.path[0])
		}
		through[at] = append(through[at], r)
	}
	out := make([]schema.Node, 0, len(nodes))
	var lastOwn, lastFlat string // the nearest agent or loop of the scope: of the part, and of the flat graph
	for i, n := range nodes {
		var flat schema.Node
		here, below, err := split(rs, n.ID)
		if err != nil {
			return nil, err
		}
		below = append(below, through[i]...)
		lv, ref, use := n.Use()
		switch {
		case !use:
			if len(below) > 0 && n.Body == nil {
				return nil, below[0].fail("node %s holds no nodes", n.ID)
			}
			if flat, err = x.inline(f, n, sc); err == nil {
				err = setFields(&flat, n.Node, n.ID, here)
			}
		case lv == schema.LevelStep || lv == schema.LevelLoop:
			// Past a use of a loop, a path may name one of its reviewers, then a parameter of its step: no more.
			for _, r := range below {
				switch {
				case lv == schema.LevelStep:
					return nil, r.fail("node %s is a use of %s %s, which holds no nodes", n.ID, singular(lv), ref)
				case len(r.path) > 1:
					return nil, r.fail("node %s is a use of %s %s, which holds no nodes: past it, a path names one of its reviewers, then a parameter of that reviewer's step", n.ID, singular(lv), ref)
				}
			}
			var giv map[string]given
			if ref, giv, err = useGiven(fmt.Sprintf("%s: node %s (%s %s)", f.g, n.ID, singular(lv), ref), n, lv, ref, here); err != nil {
				return nil, err
			}
			if lv == schema.LevelStep {
				flat, err = x.stepUse(f, n, ref, sc, giv, flatPath(at, n.ID))
			} else {
				flat, err = x.loopUse(f, n, ref, sc, giv, below, flatPath(at, n.ID))
			}
		default:
			who := fmt.Sprintf("%s: the use of graph %s", f.g, ref)
			if n.ID != "" {
				who += " as " + n.ID
			}
			ref, giv, err := useGiven(who, n, lv, ref, here)
			if err != nil {
				return nil, err
			}
			included, err := x.include(f, n, ref, sc, giv, flatPath(at, n.ID), below)
			if err != nil {
				return nil, err
			}
			for _, m := range included {
				if agentOrLoop(m) {
					lastFlat = m.ID
				}
			}
			out = append(out, included...)
			continue
		}
		if err != nil {
			return nil, err
		}
		if flat.Kind == schema.KindGate && flat.Reruns == "" {
			if lastOwn == "" && (f.via != "" || lastFlat != "") {
				return nil, fmt.Errorf("%s: gate %s has no agent or loop node before it in its part to re-run when rejected: a gate re-runs a node of the part that holds it (spec §3.4)", f.g, n.ID)
			}
			if lastOwn != lastFlat {
				flat.Reruns = lastOwn
			}
		}
		f.choose(&flat)
		sc[n.ID] = flat.ID
		if n.Body != nil {
			if flat.Body, err = x.expand(f, n.Body, maps.Clone(sc), flatPath(at, n.ID), below); err != nil {
				return nil, err
			}
		}
		if agentOrLoop(flat) {
			lastOwn, lastFlat = flat.ID, flat.ID
		}
		out = append(out, flat)
	}
	return out, nil
}

// noIDInclude returns the index of the use among nodes, a graph's use with no id, whose included graph has a node of
// the id at its top level, or through its own includes with no id; -1 when none has. An include cycle is left to
// include to refuse.
func (x *expander) noIDInclude(f *frame, nodes []schema.PartNode, id string) (int, error) {
	var holds func(from *part, nodes []schema.PartNode, chain []string) (bool, error)
	holds = func(from *part, nodes []schema.PartNode, chain []string) (bool, error) {
		for _, n := range nodes {
			if n.ID == id {
				return true, nil
			}
			lv, ref, use := n.Use()
			if !use || lv != schema.LevelGraph || n.ID != "" || slices.Contains(chain, ref.String()) {
				continue
			}
			inc, err := x.part(from, ref, schema.LevelGraph)
			if err != nil {
				return false, fmt.Errorf("%s: the use of graph %s: %w", from, ref, err)
			}
			if ok, err := holds(inc, inc.graph.Nodes, append(slices.Clone(chain), ref.String())); ok || err != nil {
				return ok, err
			}
		}
		return false, nil
	}
	for i, n := range nodes {
		lv, ref, use := n.Use()
		if !use || lv != schema.LevelGraph || n.ID != "" || slices.Contains(f.chain, ref.String()) {
			continue
		}
		inc, err := x.part(f.g, ref, schema.LevelGraph)
		if err != nil {
			return -1, fmt.Errorf("%s: the use of graph %s: %w", f.g, ref, err)
		}
		ok, err := holds(inc, inc.graph.Nodes, append(slices.Clone(f.chain), ref.String()))
		if err != nil {
			return -1, err
		}
		if ok {
			return i, nil
		}
	}
	return -1, nil
}

// inline returns the flat node of an inline node of f's part: the node as written, with its id and the ids it names
// prefixed, its input names bound in sc, and its prompts under the part's folder in the process pack (spec §3.6,
// §3.7). Its body is expand's.
func (x *expander) inline(f *frame, n schema.PartNode, sc scope) (schema.Node, error) {
	out := n.Node
	out.ID = flatID(f.prefix, n.ID)
	who := fmt.Sprintf("%s: node %s", f.g, n.ID)
	fail := func(err error) (schema.Node, error) { return out, fmt.Errorf("%s: %w", who, err) }
	var err error
	// The references that name a node of the part: every id-valued field of schema.Node but input, which reads
	// a scope. A foreach's over is tasks, an init's from a file and a fanout's reviews a number.
	refs := []struct {
		field string
		at    *string
		holds bool
	}{
		{"reruns", &out.Reruns, out.Kind == schema.KindGate},
		{"deviation_from", &out.DeviationFrom, out.Kind == schema.KindGate},
		{"from", &out.From, out.Kind == schema.KindPublish || out.Kind == schema.KindTasks},
		{"back_to", &out.BackTo, true},
		{"over", &out.Over, out.Kind == schema.KindFanout},
		{"reviews", &out.Reviews, out.Kind == schema.KindAgent},
	}
	for _, r := range refs {
		if r.holds && *r.at != "" {
			if *r.at, err = f.inside(r.field, *r.at); err != nil {
				return fail(err)
			}
		}
	}
	if out.Input != nil || out.Reviews != "" {
		entries := slices.Clone(n.Input)
		if n.Reviews != "" && out.Kind == schema.KindAgent && !slices.Contains(entries, n.Reviews) {
			entries = append(entries, n.Reviews)
		}
		ids, names, err := x.reads(f, entries, n.InputNames, sc)
		if err != nil {
			return fail(err)
		}
		if out.Input != nil {
			out.Input = slices.Clip(ids[:len(n.Input)])
		}
		out.InputNames = names
		if err := distinctNames(ids, names); err != nil {
			return fail(err)
		}
	}
	if out.Prompt != "" {
		if out.Prompt, err = x.prompt(f.g, out.Prompt); err != nil {
			return fail(err)
		}
	}
	src := f.from(nil, n.ID)
	if n.Reviewers != nil {
		out.Reviewers = slices.Clone(n.Reviewers)
		for i := range out.Reviewers {
			r := &out.Reviewers[i]
			fail := func(err error) (schema.Node, error) { return fail(fmt.Errorf("reviewer %s: %w", r.ID, err)) }
			if r.Prompt, err = x.prompt(f.g, r.Prompt); err != nil {
				return fail(err)
			}
			if r.Input != nil {
				if r.Input, r.InputNames, err = x.reads(f, r.Input, r.InputNames, sc); err != nil {
					return fail(err)
				}
				if err := distinctNames(r.Input, r.InputNames); err != nil {
					return fail(err)
				}
			}
			x.keys[out.SessionKey(*r)] = src
		}
	}
	if err := x.place(out.ID, src); err != nil {
		return fail(err)
	}
	return out, nil
}

// reads turns the entries a node of f's part reads into flat ids: a built-in source is itself, and any other name
// reads what sc maps it to. For each id that differs from the name its prompt uses (the part's input_names, else
// the entry), it returns the name (spec §3.6).
func (x *expander) reads(f *frame, entries []string, written map[string]string, sc scope) ([]string, map[string]string, error) {
	ids := make([]string, 0, len(entries))
	var names map[string]string
	nameOf := map[string]string{}
	for _, e := range entries {
		id, ok := sc[e]
		switch {
		case slices.Contains(schema.BuiltinSources(), e):
			id = e
		case !ok:
			return nil, nil, x.unbound(f, fmt.Sprintf("it reads %s, which is not a node before it in its scope, an input of %s or a built-in source", e, f.g), e)
		}
		if other, dup := nameOf[id]; dup {
			return nil, nil, fmt.Errorf("it reads %s and %s, which are both node %s", other, e, id)
		}
		nameOf[id] = e
		ids = append(ids, id)
		name := e
		if w, ok := written[e]; ok {
			name = w
		}
		if name != id {
			if names == nil {
				names = map[string]string{}
			}
			names[id] = name
		}
	}
	return ids, names, nil
}

// prompt writes the part's prompt file into the process pack and returns its path there.
func (x *expander) prompt(p *part, file string) (string, error) {
	at, b, err := p.prompt(file)
	if err != nil {
		return "", err
	}
	x.files[at] = b
	return at, nil
}

// step returns the step of part s with its parameters' values set from giv (values), recorded under at, and the
// path of its prompt in the process pack.
func (x *expander) step(s *part, giv map[string]given, at string) (schema.Step, string, error) {
	st := *s.step
	vals, err := x.values(s, giv, at)
	if err != nil {
		return st, "", err
	}
	for _, val := range vals {
		switch v := val.value; val.prm.Sets {
		case "max_turns":
			st.MaxTurns = v.(int)
		case "max_tokens":
			st.MaxTokens = v.(int)
		case "timeout":
			st.Timeout = v.(schema.Duration)
		case "role":
			st.Role = v.(string)
		}
	}
	prompt, err := x.prompt(s, st.Prompt)
	if err != nil {
		return st, "", fmt.Errorf("%s: %w", s, err)
	}
	return st, prompt, nil
}

// stepUse returns the agent node a use of a step becomes: the step's fields, its parameters from giv, and the use's
// id, reviews and repo. at is the use's path in the process record.
func (x *expander) stepUse(f *frame, n schema.PartNode, ref schema.Ref, sc scope, giv map[string]given, at string) (schema.Node, error) {
	who := fmt.Sprintf("%s: node %s (step %s)", f.g, n.ID, ref)
	fail := func(err error) (schema.Node, error) { return schema.Node{}, fmt.Errorf("%s: %w", who, err) }
	s, err := x.part(f.g, ref, schema.LevelStep)
	if err != nil {
		return fail(err)
	}
	st, prompt, err := x.step(s, giv, at)
	if err != nil {
		return fail(err)
	}
	if err := bindsOnly(n, s, st.Input); err != nil {
		return fail(err)
	}
	input, names, unbound, err := x.bind(f, n, st.Input, sc)
	if err != nil {
		return fail(err)
	}
	out := schema.Node{
		ID: flatID(f.prefix, n.ID), Kind: schema.KindAgent, Role: st.Role, Prompt: prompt, ReadOnly: st.ReadOnly,
		MaxTurns: st.MaxTurns, MaxTokens: st.MaxTokens, Skills: slices.Clone(st.Skills), Input: input, Output: st.Output,
		InputNames: names, Unbound: unbound, Timeout: st.Timeout, Repo: n.Repo, Scratch: st.Scratch, When: st.When,
	}
	read := input
	if n.Reviews != "" {
		if out.Reviews, err = f.inside("reviews", n.Reviews); err != nil {
			return fail(err)
		}
		read = append(slices.Clone(input), out.Reviews)
	}
	if err := distinctNames(read, names); err != nil {
		return fail(err)
	}
	if err := x.place(out.ID, f.from(s, n.ID)); err != nil {
		return fail(err)
	}
	return out, nil
}

// loopUse returns the loop node a use of a loop becomes: the loop's fields and its reviewers from their steps, with
// the use's id and repo. An implementer: leaf gives realm: leaf, the task leaf's realm giving the prompt and the
// checks. Its parameters take their values from giv; at is the use's path in the process record, and a reviewer's
// step's parameters are recorded under the reviewer's id below it. below are the graph parameters that go on past the
// use, each to a reviewer's id and a parameter of its step (reviewerGiven).
func (x *expander) loopUse(f *frame, n schema.PartNode, ref schema.Ref, sc scope, giv map[string]given, below []reach, at string) (schema.Node, error) {
	who := fmt.Sprintf("%s: node %s (loop %s)", f.g, n.ID, ref)
	fail := func(err error) (schema.Node, error) { return schema.Node{}, fmt.Errorf("%s: %w", who, err) }
	lp, err := x.part(f.g, ref, schema.LevelLoop)
	if err != nil {
		return fail(err)
	}
	l, err := x.loop(lp, giv, at)
	if err != nil {
		return fail(err)
	}
	own, err := ownReviewers(lp)
	if err != nil {
		return fail(err)
	}
	held := make([]string, len(l.Reviewers))
	for i, r := range l.Reviewers {
		held[i] = r.ID
	}
	// The refusal of a reviewer id is the delta's message as it stands: it names the loop by its path.
	rgiv, err := reviewerGiven(below, own, held, at)
	if err != nil {
		return schema.Node{}, err
	}
	type reviewer struct {
		id     string
		part   *part
		step   schema.Step
		prompt string
	}
	var reviewers []reviewer
	names := slices.Clone(l.Input)
	for _, r := range l.Reviewers {
		sref, err := schema.ParseRef(r.Step)
		if err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.ID, err))
		}
		s, err := x.part(lp, sref, schema.LevelStep)
		if err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.ID, err))
		}
		st, prompt, err := x.step(s, rgiv[r.ID], flatPath(at, r.ID))
		if err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.ID, err))
		}
		if err := reviewerStep(s, st); err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.ID, err))
		}
		reviewers = append(reviewers, reviewer{r.ID, s, st, prompt})
		for _, name := range st.Input {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if err := bindsOnly(n, lp, names); err != nil {
		return fail(err)
	}
	input, inNames, unbound, err := x.bind(f, n, l.Input, sc)
	if err != nil {
		return fail(err)
	}
	if err := distinctNames(input, inNames); err != nil {
		return fail(err)
	}
	out := schema.Node{
		ID: flatID(f.prefix, n.ID), Kind: schema.KindLoop, RealmFrom: schema.RealmLeaf, Role: l.Role, MaxTurns: l.MaxTurns,
		MaxTokens: l.MaxTokens, Input: input, Output: l.Output, InputNames: inNames, Unbound: unbound, Timeout: l.Timeout, Repo: n.Repo,
		Attempts: l.Attempts, Scenarios: l.Scenarios, ScenariosTimeout: l.ScenariosTimeout,
		Full: l.Full, ChecksFirst: l.ChecksFirst,
	}
	src := f.from(lp, n.ID)
	for _, r := range reviewers {
		rin, rnames, runbound, err := x.bind(f, n, r.step.Input, sc)
		if err == nil {
			err = distinctNames(rin, rnames)
		}
		if err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.id, err))
		}
		out.Reviewers = append(out.Reviewers, schema.Reviewer{
			ID: r.id, Role: r.step.Role, Prompt: r.prompt, Skills: slices.Clone(r.step.Skills), MaxTurns: r.step.MaxTurns,
			MaxTokens: r.step.MaxTokens, Timeout: r.step.Timeout, Input: rin, Output: r.step.Output, InputNames: rnames, Unbound: runbound,
		})
		x.keys[out.SessionKey(out.Reviewers[len(out.Reviewers)-1])] = src.reviewer(r.part)
	}
	if err := x.place(out.ID, src); err != nil {
		return fail(err)
	}
	return out, nil
}

// loop returns the loop of part lp with its parameters' values set. It refuses a switch the engine does not offer,
// and a step implementer: the loop node it would become is not one this resolver gives. Its refusals are its use's
// to name.
func (x *expander) loop(lp *part, giv map[string]given, at string) (schema.Loop, error) {
	l := *lp.loop
	vals, err := x.values(lp, giv, at)
	if err != nil {
		return l, err
	}
	for _, val := range vals {
		switch v, field := val.value, val.prm.Sets; field {
		case "attempts":
			l.Attempts = v.(int)
		case "max_turns":
			l.MaxTurns = v.(int)
		case "max_tokens":
			l.MaxTokens = v.(int)
		case "timeout":
			l.Timeout = v.(schema.Duration)
		case "scenarios_timeout":
			l.ScenariosTimeout = v.(schema.Duration)
		case "role":
			l.Role = v.(string)
		case "implementer":
			l.Implementer = v.(string)
		case "reviewers":
			// A reviewer set by a parameter of kind steps takes its step's part name as id (spec §3.3).
			if l.Reviewers, err = schema.ReviewersFromSteps(v.([]string)); err != nil {
				return l, fmt.Errorf("parameter %s of %s, its value from the %s %v", val.name, lp, val.layer, err)
			}
		default:
			name, _ := strings.CutPrefix(field, "switches.")
			l.Switches = maps.Clone(l.Switches)
			if l.Switches == nil {
				l.Switches = map[string]bool{}
			}
			l.Switches[name] = v.(bool)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(l.Switches)) {
		if !slices.Contains(x.req.Switches, name) {
			offered := "none"
			if len(x.req.Switches) > 0 {
				offered = strings.Join(x.req.Switches, ", ")
			}
			return l, fmt.Errorf("the switch %s is not one the engine offers (it offers: %s)", name, offered)
		}
	}
	if l.Implementer != schema.LoopImplementerLeaf {
		ref, err := schema.ParseRef(l.Implementer)
		if err != nil {
			return l, fmt.Errorf("implementer: %w", err)
		}
		if _, err := x.part(lp, ref, schema.LevelStep); err != nil {
			return l, fmt.Errorf("implementer: %w", err)
		}
		return l, fmt.Errorf("implementer %s: a loop whose implementer is a step is not resolved yet; a loop resolves with implementer: %s, the task leaf's realm giving its prompt and checks", ref, schema.LoopImplementerLeaf)
	}
	return l, nil
}

// ownReviewers returns the ids of the loop's own reviewers (spec §3.5): its written reviewers, and the reviewers its
// parameter of kind steps gives by default, each id its step's part name (schema.ReviewersFromSteps).
func ownReviewers(lp *part) ([]string, error) {
	var ids []string
	for _, r := range lp.loop.Reviewers {
		ids = append(ids, r.ID)
	}
	for _, name := range slices.Sorted(maps.Keys(lp.loop.Params)) {
		prm := lp.loop.Params[name]
		if prm.Sets != "reviewers" {
			continue
		}
		v, err := prm.Value(prm.Default)
		if err == nil {
			var rs []schema.LoopReviewer
			if rs, err = schema.ReviewersFromSteps(v.([]string)); err == nil {
				for _, r := range rs {
					ids = append(ids, r.ID)
				}
			}
		}
		if err != nil {
			return nil, fmt.Errorf("parameter %s of %s, its default: %w", name, lp, err)
		}
	}
	return ids, nil
}

// reviewerStep checks that a step may be a loop's reviewer (spec §3.2): it returns the review, and runs neither in a
// scratch workspace, read-only nor on a condition.
func reviewerStep(s *part, st schema.Step) error {
	var field string
	switch {
	case st.Output != string(schema.ContractReview):
		return fmt.Errorf("%s outputs %s: a reviewer's step returns %s", s, st.Output, schema.ContractReview)
	case st.Scratch:
		field = "scratch"
	case st.ReadOnly:
		field = "read_only"
	case st.When != "":
		field = "when"
	default:
		return nil
	}
	return fmt.Errorf("%s sets %s: a reviewer's step sets no scratch, read_only or when; the loop runs it in the leaf", s, field)
}

// bindsOnly refuses a bind entry, bound or null, that names no input name of the used part (names, its reviewers'
// included).
func bindsOnly(n schema.PartNode, p *part, names []string) error {
	for _, name := range slices.Sorted(maps.Keys(boundNames(n))) {
		if !slices.Contains(names, name) {
			return fmt.Errorf("bind %s: %s is not an input name of %s (its input: %s)", name, name, p, strings.Join(names, ", "))
		}
	}
	return nil
}

// boundNames is the set of the names a use's bind writes, null ones included.
func boundNames(n schema.PartNode) map[string]bool {
	out := map[string]bool{}
	for name := range n.Bind {
		out[name] = true
	}
	for _, name := range n.Unbind {
		out[name] = true
	}
	return out
}

// bind turns the input names of a part a node of f's part uses into flat node ids (spec §3.4): a name the use binds
// reads the node it names, a name the use binds to null reads none, a built-in source is itself, and any other name
// reads what sc maps it to. It returns the ids, in order, for each id that differs from its name, the name (spec
// §3.6), and the names left unbound, in the order of names.
func (x *expander) bind(f *frame, n schema.PartNode, names []string, sc scope) ([]string, map[string]string, []string, error) {
	input := make([]string, 0, len(names))
	var inputNames map[string]string
	var unbound []string
	nameOf := map[string]string{}
	for _, name := range names {
		var id string
		var ok bool
		target, bound := n.Bind[name]
		builtin := slices.Contains(schema.BuiltinSources(), name)
		switch {
		case slices.Contains(n.Unbind, name):
			if builtin {
				return nil, nil, nil, fmt.Errorf("bind %s: %s is a built-in source, which Odin gives; a bind cannot change it", name, name)
			}
			unbound = append(unbound, name)
			continue
		case bound && builtin:
			return nil, nil, nil, fmt.Errorf("bind %s: %s is a built-in source, which Odin gives; a bind cannot change it", name, name)
		case bound:
			if id, ok = sc[target]; !ok {
				return nil, nil, nil, x.unbound(f, fmt.Sprintf("bind %s: %s is not a node before it in its scope", name, target), target)
			}
		case builtin:
			id = name
		default:
			if id, ok = sc[name]; !ok {
				return nil, nil, nil, x.unbound(f, fmt.Sprintf("the input name %s binds to no node: no node %s comes before it in its scope, and the use binds none (bind: {%s: <node id>})", name, name, name), name)
			}
		}
		if other, dup := nameOf[id]; dup {
			return nil, nil, nil, fmt.Errorf("the input names %s and %s both bind to node %s", other, name, id)
		}
		nameOf[id] = name
		input = append(input, id)
		if id != name {
			if inputNames == nil {
				inputNames = map[string]string{}
			}
			inputNames[id] = name
		}
	}
	return input, inputNames, unbound, nil
}

// unbound is a refusal of a name that reads no node, saying so when the name is a node an include hides.
func (x *expander) unbound(f *frame, msg, name string) error {
	if h := x.hidden(f, name); h != "" {
		msg += ": " + h
	}
	return errors.New(msg)
}

// distinctNames refuses a name that is also the id of another input the session reads, and two inputs of one name:
// its prompt could not tell them apart.
func distinctNames(read []string, names map[string]string) error {
	seen := map[string]string{}
	for _, id := range read {
		name, ok := names[id]
		if ok && slices.Contains(read, name) {
			return fmt.Errorf("the input name %s reads node %s, and %s is also the id of another of its inputs: its prompt could not tell them apart", name, id, name)
		}
		if !ok {
			name = id
		}
		if other, dup := seen[name]; dup && other != id {
			return fmt.Errorf("the inputs %s and %s are both named %s: its prompt could not tell them apart", other, id, name)
		}
		seen[name] = id
	}
	return nil
}
