package schema

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/ouroboric-dev/gungnir"
)

// The built-in sources of input: what Odin supplies to a node, beside the outputs of earlier nodes (change
// typed-boundaries). A node's input entry is a node id, which stands for that node's output, or one of these.
const (
	SourceBrief        = "brief"         // the operator's brief
	SourceDecisions    = "decisions"     // the operator's gate decisions (ygg.decisions/v1)
	SourceTask         = "task"          // the task a foreach body works on
	SourceChange       = "change"        // the task's diff
	SourceOpenFindings = "open_findings" // the findings still open against the task
	SourceCheckResults = "check_results" // the loop's check results (ygg.check/v1)
	SourceRejection    = "rejection"     // a person's rejection at a gate: its reason and decisions file
	SourceRefusal      = "refusal"       // the factory's refusal (readiness, merge, pointer, owner-decision check)
	SourceRecord       = "record"        // the run record (ygg.run-record/v1)
	SourceDate         = "date"          // today's date, from Odin
	SourceDesignInput  = "design_input"  // the run's design input (spec §4.1), which Odin copies into a scratch session's workspace
	SourceScreens      = "screens"       // the captured pictures of the task's screens (spec §9.5), for a loop and its reviewers
	SourceEarlierUI    = "earlier_ui"    // the screens and components of the project's earlier UI designs (spec §4.2), for a scratch agent
	SourceRealmRules   = "realm_rules"   // the rules of the run's realms: each realm's name, version and its template's AGENTS.md (spec §4.2), for a scratch agent
	SourceAPIContract  = "api_contract"  // the contract of the leaf the task's leaf consumes, at the commit the project records (spec §4.2), which Odin copies into the leaf
)

// The built-in sources of a graph with scenarios (change binding-contract-and-scenarios). The binding contract is no
// built-in source: a node reads it by the id of the contract node.
const (
	SourceScenarios     = "scenarios"      // the feature files of the scenarios the task names, and the ids that will run, for a loop and its reviewers
	SourceScenarioSteps = "scenario_steps" // the step patterns file of the web leaf's realm (pack.yaml scenarios.steps), for the scenarios step: an agent whose output is ygg.scenarios/v1
)

// SourceMergedFiles is the files that a need of the task's part names (Need.Files), read at the merged commit of the
// other repository (change changes-across-repositories). Odin puts them in the input folder of a loop's sessions.
const SourceMergedFiles = "merged_files"

// SourceResources is the files an operator gives a run (page briefs, reference documents, the company's rules); every
// agent node, loop and reviewer may read it wherever it stands.
const SourceResources = "resources"

// SourceProject is a copy of the project's committed files, which Odin puts in inputs/project/ of a scratch agent's
// workspace (change graph spec §3.3).
const SourceProject = "project"

// loopSources are the built-in sources a loop itself produces: its findings, its check results and its change;
// screens, the pictures of the attempt, which only a loop and its reviewers read; api_contract, a file Odin
// writes into the loop's leaf; scenarios, the feature files of the task's scenarios; and merged_files, the files that
// the task's part needs of another repository.
// Only a loop's implementer and reviewers read them, wherever the loop is; task is the one source that exists
// only inside a foreach body.
var loopSources = []string{SourceChange, SourceOpenFindings, SourceCheckResults, SourceScreens, SourceAPIContract, SourceScenarios, SourceMergedFiles}

// BuiltinSources lists the built-in sources of input, in a fixed order.
func BuiltinSources() []string {
	return []string{SourceBrief, SourceDecisions, SourceTask, SourceChange, SourceOpenFindings, SourceCheckResults,
		SourceRejection, SourceRefusal, SourceRecord, SourceDate, SourceDesignInput, SourceEarlierUI, SourceScreens,
		SourceRealmRules, SourceAPIContract, SourceMergedFiles, SourceScenarios, SourceScenarioSteps, SourceResources, SourceProject}
}

// CheckTypes checks that the graph's joins type-check: every agent node, every loop (its implementer) and every
// reviewer declares one output, a contract of Contracts(); every input is a node before it (in its scope: the
// graph, or the nodes before a foreach and those before it in its body) that has an output, or a built-in
// source, and is listed once; a loop returns the implementation (ygg.implement/v1) and its reviewers the review
// (ygg.review/v1); change, open_findings, check_results, screens, api_contract, scenarios and merged_files are sources only for a loop and its reviewers, task only
// inside a foreach body, record only for a node after the grade, realm_rules only for a scratch agent, and
// scenario_steps only for an agent whose output is the scenarios (ygg.scenarios/v1); a loop with scenarios: true
// declares the input scenarios, so its implementer sees what it is checked on; a reviews: node counts as an input; a publish node publishes a node with an
// output, a tasks node reads a plan (ygg.plan/v1), and a gate's deviation_from names a conformance
// (ygg.conformance/v1). The node a gate re-runs declares rejection, and the node a back_to names declares
// refusal, so the reason reaches the re-run. In a fanout whose body holds a review node, the review node declares
// the item's node, whose answer it reviews, and the item's node declares rejection, where a hold's findings go.
// No node id is a built-in source's name. Only agents, loops and
// reviewers declare input and output; the graph schema refuses them on the other kinds. The error names the node
// and the field. ParseGraph calls it after the checks of the graph's shape, which resolve each gate's re-run.
func (g *Graph) CheckTypes() error {
	t := &typeCheck{order: map[string]int{}}
	for _, n := range g.allNodes() {
		if n.Output == string(ContractProposal) {
			t.proposals++
		}
	}
	byID := map[string]Node{}
	for i, n := range g.All() {
		if slices.Contains(BuiltinSources(), n.ID) {
			return fmt.Errorf("node %s: the id is a built-in source's name", n.ID)
		}
		t.order[n.ID] = i
		byID[n.ID] = n
	}
	if err := t.scope(g.Nodes, map[string]string{}, false); err != nil {
		return err
	}
	for _, n := range g.All() {
		if target, ok := byID[n.Reruns]; ok && n.Kind == KindGate && !slices.Contains(target.Input, SourceRejection) {
			return fmt.Errorf("node %s: %s re-runs it on a rejection; declare %s in its input", target.ID, n.ID, SourceRejection)
		}
		if target, ok := byID[n.Reruns]; ok && n.Kind == KindGate && n.Gate == gungnir.GateUI && target.Output != string(ContractUI) && !feedsUIFanout(g, target.ID) {
			return fmt.Errorf("node %s: gate %s shows the prototypes of a UI design, so it re-runs a node whose output is %s, and %s outputs %s", n.ID, n.Gate, ContractUI, target.ID, outputName(target.Output))
		}
		if target, ok := byID[n.BackTo]; ok && !slices.Contains(target.Input, SourceRefusal) {
			return fmt.Errorf("node %s: %s goes back to it with a refusal; declare %s in its input", target.ID, n.ID, SourceRefusal)
		}
		if review, ok := n.ReviewNode(); ok {
			item := n.Body[0]
			if !slices.Contains(review.Input, item.ID) {
				return fmt.Errorf("node %s: it reviews the answer of %s; declare %s in its input", review.ID, item.ID, item.ID)
			}
			if !slices.Contains(item.Input, SourceRejection) {
				return fmt.Errorf("node %s: a hold of %s asks it again with the findings; declare %s in its input", item.ID, review.ID, SourceRejection)
			}
		}
	}
	return nil
}

// feedsUIFanout says whether a fanout that assembles ygg.ui/v1 reads the node id through its over. A UI gate may
// re-run such a node: a rejection of the assembled design goes back to the outline the screens come from.
func feedsUIFanout(g *Graph, id string) bool {
	for _, n := range g.All() {
		if n.Kind == KindFanout && n.Over == id && n.Assemble == string(ContractUI) {
			return true
		}
	}
	return false
}

// typeCheck holds the walk order of every node id, which tells a node that comes after from one that is out of
// scope.
type typeCheck struct {
	order     map[string]int
	proposals int // how many nodes of the graph, bodies included, output ygg.proposal/v1
}

// scope checks the nodes of one scope in order. visible maps the ids of the nodes before them, those of the
// enclosing scopes included, to their output ("" for a node with none); it is the scope's own copy. body says
// the scope is a foreach body.
func (t *typeCheck) scope(nodes []Node, visible map[string]string, body bool) error {
	graded := false
	for _, n := range nodes {
		if err := t.node(n, visible, place{body: body, graded: graded}); err != nil {
			return err
		}
		visible[n.ID] = n.Output
		graded = graded || n.Kind == KindGrade
		if n.Kind == KindForeach || n.Kind == KindFanout {
			if err := t.scope(n.Body, cloneScope(visible), n.Kind == KindForeach); err != nil {
				return err
			}
		}
	}
	return nil
}

func cloneScope(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// place says where a node stands, which decides the built-in sources it may read.
type place struct {
	body   bool // inside a foreach body
	graded bool // after the grade node
}

func (t *typeCheck) node(n Node, visible map[string]string, at place) error {
	switch n.Kind {
	case KindAgent, KindLoop:
		if err := checkNodeOutput(n); err != nil {
			return err
		}
		input := n.Input
		if n.Reviews != "" && !slices.Contains(input, n.Reviews) {
			input = append(slices.Clone(input), n.Reviews)
		}
		if err := t.inputs("node "+n.ID, input, n, visible, at); err != nil {
			return err
		}
		if err := checkUnbound("node "+n.ID, n.Unbound, n.Input, n.InputNames); err != nil {
			return err
		}
		if n.Scenarios && !slices.Contains(n.Input, SourceScenarios) {
			return fmt.Errorf("node %s: scenarios: true runs the task's scenarios, so the loop declares the input %s, which its implementer reads", n.ID, SourceScenarios)
		}
		if n.When == WhenUIRealm && !slices.ContainsFunc(input, func(in string) bool { return visible[in] == string(ContractSpec) }) {
			return fmt.Errorf("node %s: when: %s needs an input whose output is %s, which names the leaves", n.ID, WhenUIRealm, ContractSpec)
		}
		for _, r := range n.Reviewers {
			who := fmt.Sprintf("node %s: reviewer %s", n.ID, r.ID)
			if err := checkReviewerOutput(who, r); err != nil {
				return err
			}
			if err := t.inputs(who, r.Input, n, visible, at); err != nil {
				return err
			}
			if err := checkUnbound(who, r.Unbound, r.Input, r.InputNames); err != nil {
				return err
			}
		}
	case KindPublish:
		out, ok := visible[n.From]
		if !ok || out == "" {
			return fmt.Errorf("node %s: from %s is not a node before it with an output", n.ID, n.From)
		}
		if n.Layout == LayoutChange {
			if err := checkChangeLayout(n, out, visible, t.proposals); err != nil {
				return err
			}
		}
	case KindTasks:
		out, ok := visible[n.From]
		switch {
		case !ok:
			return fmt.Errorf("node %s: from %s is not a node before it: it names the node whose output is the plan", n.ID, n.From)
		case out != string(ContractPlan):
			return fmt.Errorf("node %s: from %s outputs %s, not %s", n.ID, n.From, outputName(out), ContractPlan)
		}
	case KindGate:
		if n.DeviationFrom == "" {
			break
		}
		if out := visible[n.DeviationFrom]; out != string(ContractConformance) {
			return fmt.Errorf("node %s: deviation_from %s outputs %s, not %s", n.ID, n.DeviationFrom, outputName(out), ContractConformance)
		}
	}
	return nil
}

// checkChangeLayout checks a publish node with layout: change: it publishes a proposal, a delta or a plan, and the
// graph holds exactly one node, anywhere, whose output is the proposal, which comes before the publish; its slug
// names the change folder (change graph spec §3.7). proposals is how many such nodes the graph holds.
func checkChangeLayout(n Node, out string, visible map[string]string, proposals int) error {
	if !slices.Contains([]string{string(ContractProposal), string(ContractDelta), string(ContractPlan)}, out) {
		return fmt.Errorf("node %s: layout: %s publishes %s, %s or %s, not %s", n.ID, LayoutChange, ContractProposal, ContractDelta, ContractPlan, outputName(out))
	}
	switch {
	case proposals == 0:
		return fmt.Errorf("node %s: layout: %s needs exactly one node in the graph whose output is %s; there is none", n.ID, LayoutChange, ContractProposal)
	case proposals > 1:
		return fmt.Errorf("node %s: layout: %s needs exactly one node in the graph whose output is %s; there are %d", n.ID, LayoutChange, ContractProposal, proposals)
	case !slices.Contains(slices.Collect(maps.Values(visible)), string(ContractProposal)):
		return fmt.Errorf("node %s: layout: %s needs the node whose output is %s before it; it comes after", n.ID, LayoutChange, ContractProposal)
	}
	return nil
}

// checkNodeOutput checks the output of an agent or a loop: a contract, and for a loop the implementation. A graph
// part runs it on each inline node too (ParseGraphPart).
func checkNodeOutput(n Node) error {
	if err := checkOutput("node "+n.ID, n.Output); err != nil {
		return err
	}
	if n.Kind == KindLoop && n.Output != string(ContractImplement) {
		return fmt.Errorf("node %s: output %s must be %s: a loop returns the implementation", n.ID, n.Output, ContractImplement)
	}
	return nil
}

// checkReviewerOutput checks the output of a loop's reviewer: a contract, the review. who names the node and the
// reviewer.
func checkReviewerOutput(who string, r Reviewer) error {
	if err := checkOutput(who, r.Output); err != nil {
		return err
	}
	if r.Output != string(ContractReview) {
		return fmt.Errorf("%s: output %s must be %s: a reviewer returns the review", who, r.Output, ContractReview)
	}
	return nil
}

func outputName(out string) string {
	if out == "" {
		return "nothing"
	}
	return out
}

// checkOutput checks that an output names a contract. who is the start of the message: the node, or the node
// and its reviewer.
func checkOutput(who, out string) error {
	if out == "" {
		return fmt.Errorf("%s has no output: every agent session returns one contract", who)
	}
	if !slices.Contains(Contracts(), Contract(out)) {
		return fmt.Errorf("%s: output %s is not a contract", who, out)
	}
	return nil
}

// inputs checks one input list. who starts the message; n is the node the list belongs to (a loop, for its
// reviewers).
func (t *typeCheck) inputs(who string, input []string, n Node, visible map[string]string, at place) error {
	seen := map[string]bool{}
	for _, in := range input {
		if seen[in] {
			return fmt.Errorf("%s: input %s is listed twice", who, in)
		}
		seen[in] = true
		switch {
		case !at.body && in == SourceTask:
			return fmt.Errorf("%s: input %s is a source only inside a foreach body", who, in)
		case n.Kind != KindLoop && slices.Contains(loopSources, in):
			return fmt.Errorf("%s: input %s is a source only for a loop and its reviewers", who, in)
		case !at.graded && in == SourceRecord:
			return fmt.Errorf("%s: input %s is a source only for a node after the grade", who, in)
		case in == SourceRealmRules && !(n.Kind == KindAgent && n.Scratch):
			return fmt.Errorf("%s: input %s is a source only for a scratch agent", who, in)
		case in == SourceProject && !(n.Kind == KindAgent && n.Scratch):
			return fmt.Errorf("%s: input %s is a source only for a scratch agent", who, in)
		case in == SourceScenarioSteps && !(n.Kind == KindAgent && n.Output == string(ContractScenarios)):
			return fmt.Errorf("%s: input %s is a source only for an agent whose output is %s", who, in, ContractScenarios)
		}
		if out, ok := visible[in]; ok {
			if out == "" {
				return fmt.Errorf("%s: input %s is a node with no output", who, in)
			}
			continue
		}
		if pos, ok := t.order[in]; ok {
			switch {
			case in == n.ID && who == "node "+n.ID:
				return fmt.Errorf("%s: input %s names itself", who, in)
			case in == n.ID:
				return fmt.Errorf("%s: input %s names its own loop, whose output comes after the review", who, in)
			}
			if pos >= t.order[n.ID] {
				return fmt.Errorf("%s: input %s is a node that comes after it", who, in)
			}
			return fmt.Errorf("%s: input %s is a node out of its scope (inside a foreach body)", who, in)
		}
		if !slices.Contains(BuiltinSources(), in) {
			return fmt.Errorf("%s: input %s is neither a node nor a built-in source", who, in)
		}
	}
	return nil
}

// PromptInputs returns the inputs a prompt names, each once, in the order the prompt first names them. A prompt
// names an input when it holds, in backticks, the name of a built-in source or one of outputs, the ids of the
// graph's nodes that declare an output. A backticked word that is neither is ignored, and so is prose without
// backticks (change typed-boundaries, ruling R66). A backticked name inside a fenced code block counts as
// named. Backticks are for the session's inputs: write an example node id, or the node's own id, as plain prose.
func PromptInputs(text string, outputs []string) []string {
	var names []string
	for _, m := range backticked.FindAllStringSubmatch(text, -1) {
		word := m[1]
		if slices.Contains(names, word) {
			continue
		}
		if slices.Contains(BuiltinSources(), word) || slices.Contains(outputs, word) {
			names = append(names, word)
		}
	}
	return names
}

// backticked finds a span of text in backticks that stays on one line.
var backticked = regexp.MustCompile("`([^`\n]+)`")

// CheckPrompts checks that every prompt names only the inputs its session declares. dir is the graph pack's
// folder, where the prompt paths resolve. It walks every session, the agent nodes, the loops, a loop's
// reviewers and the bodies of foreach nodes at any depth, reads its prompt and refuses the first input the
// prompt names (see PromptInputs) that the session's input does not list. A session with no prompt, such as a
// loop whose implementer prompt the realm gives, is skipped: Odin checks that prompt with PromptInputs. A prompt
// path outside dir, or a prompt file that cannot be read, is refused. The error names the graph file, the node
// (and the reviewer), the prompt and the input.
func (g *Graph) CheckPrompts(dir string) error {
	return g.checkPrompts(func(prompt string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, prompt)) })
}

// CheckPromptFiles is CheckPrompts on prompts held in memory: files maps a path of the pack, with slashes, to the
// prompt's bytes. A prompt path names the entry of its clean slash form.
func (g *Graph) CheckPromptFiles(files map[string][]byte) error {
	return g.checkPrompts(func(prompt string) ([]byte, error) {
		p := path.Clean(filepath.ToSlash(prompt))
		if b, ok := files[p]; ok {
			return b, nil
		}
		return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
	})
}

// checkPrompts is CheckPrompts with read giving the bytes of a prompt path, which is local.
func (g *Graph) checkPrompts(read func(prompt string) ([]byte, error)) error {
	var outputs []string
	for _, n := range g.allNodes() {
		if n.Output != "" {
			outputs = append(outputs, n.ID)
		}
	}
	file := g.file
	if file == "" {
		file = "graph.yaml"
	}
	// An input_names value is a name a prompt may use: the id the resolver prefixed is not what it says.
	for _, n := range g.allNodes() {
		outputs = append(outputs, slices.Collect(maps.Values(n.InputNames))...)
		for _, r := range n.Reviewers {
			outputs = append(outputs, slices.Collect(maps.Values(r.InputNames))...)
		}
	}
	c := promptCheck{file: file, read: read, outputs: outputs}
	return c.nodes(g.Nodes)
}

// allNodes returns every node of the graph, the bodies of foreach nodes at any depth included.
func (g *Graph) allNodes() []Node {
	var out []Node
	var walk func(nodes []Node)
	walk = func(nodes []Node) {
		for _, n := range nodes {
			out = append(out, n)
			walk(n.Body)
		}
	}
	walk(g.Nodes)
	return out
}

type promptCheck struct {
	file    string
	read    func(prompt string) ([]byte, error)
	outputs []string
}

func (c promptCheck) nodes(nodes []Node) error {
	for _, n := range nodes {
		if n.Kind == KindAgent || n.Kind == KindLoop {
			input := n.Input
			if n.Reviews != "" {
				input = append(slices.Clone(input), n.Reviews)
			}
			if err := c.session("node "+n.ID, n.Prompt, named(input, n.InputName)); err != nil {
				return err
			}
			for _, r := range n.Reviewers {
				if err := c.session(fmt.Sprintf("node %s, reviewer %s", n.ID, r.ID), r.Prompt, named(r.Input, r.InputName)); err != nil {
					return err
				}
			}
		}
		if err := c.nodes(n.Body); err != nil {
			return err
		}
	}
	return nil
}

// named gives the names a session's prompt uses for its inputs.
func named(input []string, name func(string) string) []string {
	out := make([]string, len(input))
	for i, id := range input {
		out[i] = name(id)
	}
	return out
}

// session checks one session's prompt against the input it declares. who names the node, and the reviewer.
func (c promptCheck) session(who, prompt string, input []string) error {
	if prompt == "" {
		return nil
	}
	if !filepath.IsLocal(prompt) {
		return fmt.Errorf("%s: %s: prompt %q must be a path inside the pack", c.file, who, prompt)
	}
	data, err := c.read(prompt)
	if err != nil {
		return fmt.Errorf("%s: %s: %s cannot be read: %w", c.file, who, prompt, err)
	}
	for _, name := range PromptInputs(string(data), c.outputs) {
		if !slices.Contains(input, name) {
			return fmt.Errorf("%s: %s: %s names the input `%s`, which the session does not declare", c.file, who, prompt, name)
		}
	}
	return nil
}

// checkUnbound refuses a name that is both read (an entry of input, under its prompt name) and unbound: the use
// either binds the input or leaves it unbound (change graph spec §3.4). who names the node, and the reviewer.
func checkUnbound(who string, unbound, input []string, names map[string]string) error {
	for _, name := range unbound {
		for _, id := range input {
			if id == name || inputName(names, id) == name {
				return fmt.Errorf("%s: %s is both in its input and unbound: a use binds an input or leaves it unbound", who, name)
			}
		}
	}
	return nil
}
