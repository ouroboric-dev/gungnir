package process

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// expander expands the nodes of graph parts into flat nodes, writing the prompts they name into files and
// recording, for each flat node, the part it comes from.
type expander struct {
	*reader
	files   map[string][]byte // process pack path: bytes
	sources map[string]string // flat node id: the part, and the use, it comes from
}

func newExpander(req Request) *expander {
	return &expander{reader: newReader(req), files: map[string][]byte{}, sources: map[string]string{}}
}

// scope is the flat ids a node may read: the earlier nodes of its scope and of the scopes that enclose it.
type scope map[string]bool

// flatID is the id a node of a part gets in the flat graph: its own when prefix is empty, else "<prefix>--<id>"
// (spec §3.6).
func flatID(prefix, id string) string {
	if prefix == "" {
		return id
	}
	return prefix + "--" + id
}

// expand returns the flat nodes of one scope of graph part g, whose node ids take prefix (spec §3.6; empty for the
// graph the request runs). sc holds the flat ids visible to the first node, and grows with each node; a body sees
// the nodes before it and the node that holds it, as in schema 2.
func (x *expander) expand(g *part, nodes []schema.PartNode, sc scope, prefix string) ([]schema.Node, error) {
	out := make([]schema.Node, 0, len(nodes))
	for _, n := range nodes {
		var flat schema.Node
		var err error
		lv, ref, use := n.Use()
		switch {
		case !use:
			flat, err = x.inline(g, n, prefix)
		case lv == schema.LevelStep:
			flat, err = x.stepUse(g, n, ref, sc, prefix)
		case lv == schema.LevelLoop:
			flat, err = x.loopUse(g, n, ref, sc, prefix)
		default:
			err = fmt.Errorf("%s: the use of graph %s: a graph's use (an include) is not resolved yet", g, ref)
		}
		if err != nil {
			return nil, err
		}
		sc[flat.ID] = true
		if n.Body != nil {
			if flat.Body, err = x.expand(g, n.Body, maps.Clone(sc), prefix); err != nil {
				return nil, err
			}
		}
		out = append(out, flat)
	}
	return out, nil
}

// inline returns the flat node of an inline node of g: the node as written, its prompts under the part's folder in
// the process pack (spec §3.7). Its body is expand's.
func (x *expander) inline(g *part, n schema.PartNode, prefix string) (schema.Node, error) {
	out := n.Node
	out.ID = flatID(prefix, n.ID)
	who := fmt.Sprintf("%s: node %s", g, n.ID)
	var err error
	if out.Prompt != "" {
		if out.Prompt, err = x.prompt(g, out.Prompt); err != nil {
			return out, fmt.Errorf("%s: %w", who, err)
		}
	}
	if n.Reviewers != nil {
		out.Reviewers = slices.Clone(n.Reviewers)
		for i := range out.Reviewers {
			if out.Reviewers[i].Prompt, err = x.prompt(g, out.Reviewers[i].Prompt); err != nil {
				return out, fmt.Errorf("%s: reviewer %s: %w", who, out.Reviewers[i].ID, err)
			}
		}
	}
	x.sources[out.ID] = g.String()
	return out, nil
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

// step returns the step of part s with its parameters' values set, and the path of its prompt in the process pack.
func (x *expander) step(s *part, with map[string]any) (schema.Step, string, error) {
	st := *s.step
	vals, err := x.values(s, st.Params, with)
	if err != nil {
		return st, "", err
	}
	for _, field := range slices.Sorted(maps.Keys(vals)) {
		switch v := vals[field]; field {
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
	at, err := x.prompt(s, st.Prompt)
	if err != nil {
		return st, "", fmt.Errorf("%s: %w", s, err)
	}
	return st, at, nil
}

// stepUse returns the agent node a use of a step becomes: the step's fields, and the use's id, reviews and repo.
func (x *expander) stepUse(g *part, n schema.PartNode, ref schema.Ref, sc scope, prefix string) (schema.Node, error) {
	who := fmt.Sprintf("%s: node %s (step %s)", g, n.ID, ref)
	fail := func(err error) (schema.Node, error) { return schema.Node{}, fmt.Errorf("%s: %w", who, err) }
	s, err := x.part(g, ref, schema.LevelStep)
	if err != nil {
		return fail(err)
	}
	st, prompt, err := x.step(s, n.With)
	if err != nil {
		return fail(err)
	}
	if err := bindsOnly(n.Bind, s, st.Input); err != nil {
		return fail(err)
	}
	input, names, err := bind(n.Bind, st.Input, sc, prefix)
	if err != nil {
		return fail(err)
	}
	out := schema.Node{
		ID: flatID(prefix, n.ID), Kind: schema.KindAgent, Role: st.Role, Prompt: prompt, ReadOnly: st.ReadOnly,
		MaxTurns: st.MaxTurns, MaxTokens: st.MaxTokens, Skills: slices.Clone(st.Skills), Input: input, Output: st.Output,
		InputNames: names, Timeout: st.Timeout, Repo: n.Repo, Scratch: st.Scratch, When: st.When,
	}
	read := input
	if n.Reviews != "" {
		out.Reviews = flatID(prefix, n.Reviews)
		read = append(slices.Clone(input), out.Reviews)
	}
	if err := distinctNames(read, names); err != nil {
		return fail(err)
	}
	x.sources[out.ID] = fmt.Sprintf("%s, used as node %s of %s", s, n.ID, g)
	return out, nil
}

// loopUse returns the loop node a use of a loop becomes: the loop's fields and its reviewers from their steps, with
// the use's id and repo. An implementer: leaf gives realm: leaf, the task leaf's realm giving the prompt and the
// checks.
func (x *expander) loopUse(g *part, n schema.PartNode, ref schema.Ref, sc scope, prefix string) (schema.Node, error) {
	who := fmt.Sprintf("%s: node %s (loop %s)", g, n.ID, ref)
	fail := func(err error) (schema.Node, error) { return schema.Node{}, fmt.Errorf("%s: %w", who, err) }
	lp, err := x.part(g, ref, schema.LevelLoop)
	if err != nil {
		return fail(err)
	}
	l, err := x.loop(lp, n.With)
	if err != nil {
		return fail(err)
	}
	type reviewer struct {
		id     string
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
		st, prompt, err := x.step(s, nil)
		if err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.ID, err))
		}
		if err := reviewerStep(s, st); err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.ID, err))
		}
		reviewers = append(reviewers, reviewer{r.ID, st, prompt})
		for _, name := range st.Input {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if err := bindsOnly(n.Bind, lp, names); err != nil {
		return fail(err)
	}
	input, inNames, err := bind(n.Bind, l.Input, sc, prefix)
	if err != nil {
		return fail(err)
	}
	if err := distinctNames(input, inNames); err != nil {
		return fail(err)
	}
	out := schema.Node{
		ID: flatID(prefix, n.ID), Kind: schema.KindLoop, RealmFrom: schema.RealmLeaf, Role: l.Role, MaxTurns: l.MaxTurns,
		MaxTokens: l.MaxTokens, Input: input, Output: l.Output, InputNames: inNames, Timeout: l.Timeout, Repo: n.Repo,
		Attempts: l.Attempts,
	}
	for _, r := range reviewers {
		rin, rnames, err := bind(n.Bind, r.step.Input, sc, prefix)
		if err == nil {
			err = distinctNames(rin, rnames)
		}
		if err != nil {
			return fail(fmt.Errorf("reviewer %s: %w", r.id, err))
		}
		out.Reviewers = append(out.Reviewers, schema.Reviewer{
			ID: r.id, Role: r.step.Role, Prompt: r.prompt, Skills: slices.Clone(r.step.Skills), MaxTurns: r.step.MaxTurns,
			MaxTokens: r.step.MaxTokens, Timeout: r.step.Timeout, Input: rin, Output: r.step.Output, InputNames: rnames,
		})
	}
	x.sources[out.ID] = fmt.Sprintf("%s, used as node %s of %s", lp, n.ID, g)
	return out, nil
}

// loop returns the loop of part lp with its parameters' values set. It refuses a switch the engine does not offer,
// and a step implementer: the loop node it would become is not one this resolver gives. Its refusals are its use's
// to name.
func (x *expander) loop(lp *part, with map[string]any) (schema.Loop, error) {
	l := *lp.loop
	vals, err := x.values(lp, l.Params, with)
	if err != nil {
		return l, err
	}
	for _, field := range slices.Sorted(maps.Keys(vals)) {
		switch v := vals[field]; field {
		case "attempts":
			l.Attempts = v.(int)
		case "max_turns":
			l.MaxTurns = v.(int)
		case "max_tokens":
			l.MaxTokens = v.(int)
		case "timeout":
			l.Timeout = v.(schema.Duration)
		case "role":
			l.Role = v.(string)
		case "implementer":
			l.Implementer = v.(string)
		case "reviewers":
			// A reviewer set by a parameter of kind steps takes its step's part name as id (spec §3.3).
			l.Reviewers = nil
			for _, s := range v.([]string) {
				ref, _ := schema.ParseRef(s)
				l.Reviewers = append(l.Reviewers, schema.LoopReviewer{ID: ref.Part, Step: s})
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

// values returns the value of each parameter of part p, by the field it sets. This is the one place a use's
// values are taken: the use's with, else the parameter's default.
func (x *expander) values(p *part, params map[string]schema.Param, with map[string]any) (map[string]any, error) {
	for _, name := range slices.Sorted(maps.Keys(with)) {
		if _, ok := params[name]; !ok {
			have := "none"
			if len(params) > 0 {
				have = strings.Join(slices.Sorted(maps.Keys(params)), ", ")
			}
			return nil, fmt.Errorf("with %s: %s is not a parameter of %s (its parameters: %s)", name, name, p, have)
		}
	}
	out := map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(params)) {
		prm := params[name]
		v, layer := prm.Default, "part"
		if w, ok := with[name]; ok {
			v, layer = w, "graph"
		}
		val, err := prm.Value(v)
		if err != nil {
			return nil, fmt.Errorf("parameter %s of %s, its value from the %s: %v", name, p, layer, err)
		}
		out[prm.Sets] = val
	}
	return out, nil
}

// bindsOnly refuses a bind entry that names no input name of the used part (names, its reviewers' included).
func bindsOnly(binds map[string]string, p *part, names []string) error {
	for _, name := range slices.Sorted(maps.Keys(binds)) {
		if !slices.Contains(names, name) {
			return fmt.Errorf("bind %s: %s is not an input name of %s (its input: %s)", name, name, p, strings.Join(names, ", "))
		}
	}
	return nil
}

// bind turns the input names of a used part into flat node ids (spec §3.4): a name the use binds reads that node, a
// built-in source is itself, and any other name reads the node of that id in scope. It returns the ids, in order,
// and for each id that differs from its name, the name (spec §3.6).
func bind(binds map[string]string, names []string, sc scope, prefix string) ([]string, map[string]string, error) {
	input := make([]string, 0, len(names))
	var inputNames map[string]string
	nameOf := map[string]string{}
	for _, name := range names {
		var id string
		target, bound := binds[name]
		builtin := slices.Contains(schema.BuiltinSources(), name)
		switch {
		case bound && builtin:
			return nil, nil, fmt.Errorf("bind %s: %s is a built-in source, which Odin gives; a bind cannot change it", name, name)
		case bound:
			if id = flatID(prefix, target); !sc[id] {
				return nil, nil, fmt.Errorf("bind %s: %s is not a node before it in its scope", name, target)
			}
		case builtin:
			id = name
		case sc[flatID(prefix, name)]:
			id = flatID(prefix, name)
		default:
			return nil, nil, fmt.Errorf("the input name %s binds to no node: no node %s comes before it in its scope, and the use binds none (bind: {%s: <node id>})", name, name, name)
		}
		if other, dup := nameOf[id]; dup {
			return nil, nil, fmt.Errorf("the input names %s and %s both bind to node %s", other, name, id)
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
	return input, inputNames, nil
}

// distinctNames refuses a name that is also the id of another input the session reads: its prompt could not tell
// the two apart. Names are distinct among themselves, since each comes from one entry of a part's input.
func distinctNames(read []string, names map[string]string) error {
	for _, id := range read {
		name, ok := names[id]
		if ok && slices.Contains(read, name) {
			return fmt.Errorf("the input name %s reads node %s, and %s is also the id of another of its inputs: its prompt could not tell them apart", name, id, name)
		}
	}
	return nil
}
