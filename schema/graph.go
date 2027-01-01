package schema

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ouroboric-dev/gungnir"
	"go.yaml.in/yaml/v3"
)

// GraphSchema is the graph schema version this Gungnir reads: the highest number a graph.yaml may state
// in its schema field.
const GraphSchema = 2

// Graph is a graph pack's graph.yaml. Nodes run in order.
type Graph struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
	Schema  int    `yaml:"schema"` // the graph schema version, at least 1 and at most GraphSchema
	Nodes   []Node `yaml:"nodes"`
	// Roles says which agent and model a role has, and with which effort; optional. It is what the file writes: a reader
	// asks Node.Choice and Reviewer.Choice, which hold it at each step.
	Roles map[string]Choice `yaml:"roles"`

	file string // the graph file's name, for the errors of CheckPrompts; set by ParseGraph
}

// Chosen is the choice for one step, and the graph that made it.
type Chosen struct {
	Choice `yaml:",inline"`
	Graph  string `yaml:"graph"` // <library>/<graph>, or a graph pack's name
}

// NodeKind is what a node does.
type NodeKind string

const (
	KindExec    NodeKind = "exec"    // runs a command
	KindAgent   NodeKind = "agent"   // runs one agent session
	KindGate    NodeKind = "gate"    // an approval point
	KindMerge   NodeKind = "merge"   // lands a leaf's run branch on its main, through the merge gate
	KindPointer NodeKind = "pointer" // moves a leaf's pointer in its parent umbrella, one level
	KindLoop    NodeKind = "loop"    // implement, check and fix with a bounded number of attempts (spec §4.2, §4.6, §7.3)
	KindForeach NodeKind = "foreach" // repeats its body for every ready task of the plan, in the leaf the task names (spec §4.2)
	KindPublish NodeKind = "publish" // Odin copies a scratch agent's output into the project and commits it (spec §3.3 rule 1)
	KindTasks   NodeKind = "tasks"   // Odin reads the plan's typed output, checks every task is ready, and writes features.json (spec §4.2)
	KindInit    NodeKind = "init"    // makes the spec's leaves part of the run; with creates: true, Odin creates those the project lacks, each from its realm's template (spec §4.2, §4.1)
	KindFanout  NodeKind = "fanout"  // runs its one scratch agent once for each item of an earlier agent's list, a review node after it when the body holds one, and Odin assembles the answers into one contract
	KindGrade   NodeKind = "grade"   // Odin stops every sandbox, exports the project's /app and grades it against the hidden suite; the last node of a graph (spec §11)
)

// DefaultReturns is how many times a refusal may send a run back into the node named by back_to when the
// node sets no returns, and MaxReturns the most it may set.
const (
	DefaultReturns = 2
	MaxReturns     = 5
)

// Recheck is a merge or pointer node's recheck: whether the node runs its checks again on a commit whose checks
// passed earlier in the run (change checks-run-once, spec §4.5).
type Recheck string

const (
	RecheckAlways  Recheck = "always"  // every check runs again, the default: a node without recheck rechecks always
	RecheckChanged Recheck = "changed" // a check runs again only when its commit or what it reads changed since it passed
)

// WhenUIRealm is the condition of an agent node that runs only when the spec it reads names a leaf of a UI realm
// (spec §4.2, §9.4).
const WhenUIRealm = "ui-realm"

// WhenLastTask is the condition of a loop node that runs only for the last task of a leaf.
const WhenLastTask = "last-task"

// The values of a loop's full: when its checks run in full.
const (
	FullLast = "last" // on the last task of a leaf
	FullTask = "task" // on every task
)

// RealmFrom says whose files a node uses: the graph pack's (the default) or the realm of the task's leaf.
const (
	RealmLeaf = "leaf"
)

// DefaultAttempts is how many times a loop runs its implementer when the node sets no attempts (spec §4.2).
const DefaultAttempts = 3

// DefaultScenariosTimeout bounds the scenarios rung of a loop that runs the scenarios when the node sets no
// scenarios_timeout (change binding-contract-and-scenarios).
const DefaultScenariosTimeout = Duration(15 * time.Minute)

// DefaultReviews is how many times a fanout reviews one item at most when its body holds a review node and the
// node sets no reviews, and MaxReviews the most it may set. 0 switches the review off.
const (
	DefaultReviews = 2
	MaxReviews     = 5
)

// RenderSkip is the one value of a fanout's render: Odin draws no prototype of its items, so the rendered rules of the
// measured check are not held, and the static rules still are. It is for a realm with no pinned browser. A fanout
// that sets it reviews nothing, since a review judges the pictures: with a review node, its reviews is 0.
const RenderSkip = "skip"

// renderBelongs starts the reason for a render that is not on a fanout of UI screens.
const renderBelongs = "render belongs to a fanout that assembles " + string(ContractUI) + ", whose items hold the prototypes Odin draws"

// PublishLayout says where a publish node's files go: the docs folders (the default) or a change folder (change graph
// spec §3.7).
type PublishLayout string

const (
	LayoutDocs   PublishLayout = "docs"   // today's paths; the default
	LayoutChange PublishLayout = "change" // <to>/2-engineering/changes/<date>-<slug>/
)

// Node is one step of a graph. Which fields apply depends on Kind.
type Node struct {
	ID        string   `yaml:"id"`
	Kind      NodeKind `yaml:"kind"`
	Run       []string `yaml:"run"`        // exec: the command, without a shell
	Role      string   `yaml:"role"`       // agent, loop: the factory.yaml role (a loop's implementer)
	Choice    *Chosen  `yaml:"choice"`     // agent, loop: what a graph chose for Role; nil when none did, and factory.yaml says. Never written by a person
	Prompt    string   `yaml:"prompt"`     // agent, loop: the prompt file, relative to the graph
	ReadOnly  bool     `yaml:"read_only"`  // agent
	MaxTurns  int      `yaml:"max_turns"`  // agent, loop (the implementer)
	MaxTokens int      `yaml:"max_tokens"` // agent, loop (each session): input plus output tokens, not cache reads; 0 is no limit
	Skills    []string `yaml:"skills"`     // agent, loop: the skills loaded into its prompt, by name (spec §5.1)
	Input     []string `yaml:"input"`      // agent, loop (the implementer): what its prompt is built from, each a node id (that node's output) or a built-in source (change typed-boundaries)
	Output    string   `yaml:"output"`     // agent, loop (the implementer): the one contract its session returns, a Contracts() id

	// InputNames records, for an entry of Input (or Reviews), the name the prompt uses for it, when that differs from
	// the id: the resolver prefixes the ids of an included graph, and its prompts keep the short names (spec §3.6).
	InputNames map[string]string `yaml:"input_names,omitempty"`

	// Unbound names the inputs of the used part that the graph leaves unbound on purpose (bind: {name: null}): they
	// are not in Input, and Odin tells the agent the graph gives none (spec §3.4). Loops and steps only.
	Unbound []string `yaml:"unbound,omitempty"`

	Timeout Duration     `yaml:"timeout"` // exec, agent, loop (each session), merge and pointer
	Gate    gungnir.Gate `yaml:"gate"`    // gate: the approval point
	Reruns  string       `yaml:"reruns"`  // gate: the agent node a rejection re-runs; set by ParseGraph

	DeviationFrom string `yaml:"deviation_from"` // gate (spec): the scratch reviewer whose output (ygg.conformance/v1) says whether the spec deviates from the design; a deviation stops the gate (spec §7.1)

	Repo       string     `yaml:"repo"`       // exec, agent, loop, merge, pointer: a repo of the project, relative to it; "." is the project umbrella
	Checks     []string   `yaml:"checks"`     // loop, merge, pointer: pack checks run in the leaf (a loop's, in order, after each attempt)
	Attempts   int        `yaml:"attempts"`   // loop: how many attempts before it escalates; fanout: how many tries for one item within one run of the node; DefaultAttempts when unset
	Reviewers  []Reviewer `yaml:"reviewers"`  // loop: read-only agents that review each attempt once its checks pass, in order
	Acceptance []string   `yaml:"acceptance"` // pointer: pack checks run in the leaf's parent umbrella
	Generated  []string   `yaml:"generated"`  // pointer: generated files of the parent umbrella, committed with the move under the shrink guard

	Scratch bool          `yaml:"scratch"`          // agent: runs in a scratch workspace, not a leaf, and writes its documents to out/ (spec §3.3 rule 1)
	When    string        `yaml:"when"`             // agent: a condition under which it runs, WhenUIRealm; loop: WhenLastTask; Odin skips it, and what publishes it, when it does not hold
	Reviews string        `yaml:"reviews"`          // agent (scratch): an earlier scratch agent whose out/ this one reads, as reviewed/ in its own workspace (spec §4.2, the design-conformance review). On a fanout the key is a number, which ParseGraph moves to ReviewRounds
	From    string        `yaml:"from"`             // publish: the scratch agent whose output is published; tasks: the node whose output is the plan (ygg.plan/v1); init: the leaves file
	To      string        `yaml:"to"`               // publish: the folder of the project its files go to
	Layout  PublishLayout `yaml:"layout,omitempty"` // publish: LayoutDocs or LayoutChange; empty is LayoutDocs
	Leaves  string        `yaml:"leaves"`           // tasks: the leaves file of the spec stage; its leaves are the layers a task may name, beside the leaves the project has

	Recheck Recheck `yaml:"recheck"` // merge, pointer: whether the checks run again on a commit whose checks passed; read it with Rechecks

	BackTo  string `yaml:"back_to"` // merge, pointer, tasks: the earlier agent or loop node a refusal goes back into, with the refusal as its input
	Returns int    `yaml:"returns"` // merge, pointer, tasks: how many times it may go back; DefaultReturns when back_to is set and this is not

	// Parts makes a tasks node ask for the parts of a plan that changes more than one repository (Plan.Parts). Whether
	// a plan has the parts its graph asks for is Odin's check.
	Parts bool `yaml:"parts"`

	// Creates makes an init node create the repositories that the leaves file names and the project lacks: a graph that
	// builds new software says so. Without it, the node creates none, and Odin refuses such a leaves file.
	Creates bool `yaml:"creates"`

	Over      string `yaml:"over"`     // foreach: what it repeats for; only "tasks". fanout: the earlier agent node whose output holds the list
	Body      []Node `yaml:"nodes"`    // foreach: the nodes that run for each task, in the task's leaf. fanout: one scratch agent, run once for each item, and after it at most one review node (ReviewNode)
	Assemble  string `yaml:"assemble"` // fanout: the contract Odin joins the answers into; it is the node's output
	Parallel  int    `yaml:"parallel"` // fanout: how many sessions run together; 1 when unset
	Render    string `yaml:"render"`   // fanout that assembles ygg.ui/v1: RenderSkip switches the rendered check off; empty, Odin draws each prototype
	RealmFrom string `yaml:"realm"`    // loop, merge, pointer in a foreach body: "leaf", the realm of the task's leaf supplies the prompt and the checks

	// Scenarios is a loop's in a foreach body: it runs the scenarios that are due as its last rung, after the leaf's checks
	// (change binding-contract-and-scenarios).
	Scenarios bool `yaml:"scenarios"`
	// ScenariosTimeout is the longest the scenarios rung of a loop with Scenarios may run, in place of the ladder's
	// fixed limit; DefaultScenariosTimeout when unset. A loop without Scenarios takes no such key.
	ScenariosTimeout Duration `yaml:"scenarios_timeout"`
	// Full is when a loop's checks run in full, FullLast or FullTask; empty means every attempt.
	Full string `yaml:"full"`
	// ChecksFirst makes a loop run its checks before its first agent session; false when absent.
	ChecksFirst bool `yaml:"checks_first"`

	// ReviewRounds is a fanout's reviews: how many times one item is reviewed at most. ParseGraph sets it from the
	// key reviews (0 to MaxReviews); DefaultReviews when the body holds a review node and the key is unset; 0 is no
	// review. The key is Reviews on an agent, a node id, so the number has a field of its own.
	ReviewRounds int `yaml:"-"`

	// Set by Odin when it expands a foreach for one task; never in a graph file.
	Realm string `yaml:"-"` // the realm whose files this node's prompt and checks come from; empty is the graph pack
	Task  string `yaml:"-"` // the id of the task this node works for
}

// Reviewer is a read-only agent that reviews a loop's work and reports typed findings (spec §4.6, §9.5).
type Reviewer struct {
	ID        string   `yaml:"id"`
	Role      string   `yaml:"role"`
	Choice    *Chosen  `yaml:"choice"` // as a node's Choice
	Prompt    string   `yaml:"prompt"`
	Skills    []string `yaml:"skills"`
	MaxTurns  int      `yaml:"max_turns"`
	MaxTokens int      `yaml:"max_tokens"`
	Timeout   Duration `yaml:"timeout"`
	Input     []string `yaml:"input"`  // what its prompt is built from, as a node's Input
	Output    string   `yaml:"output"` // the one contract its session returns

	InputNames map[string]string `yaml:"input_names,omitempty"` // as a node's InputNames, for an entry of Input
	Unbound    []string          `yaml:"unbound,omitempty"`     // as a node's Unbound
}

// InputName returns the name the node's prompt uses for the input id: its InputNames entry, or id.
func (n Node) InputName(id string) string { return inputName(n.InputNames, id) }

// InputName returns the name the reviewer's prompt uses for the input id: its InputNames entry, or id.
func (r Reviewer) InputName(id string) string { return inputName(r.InputNames, id) }

func inputName(names map[string]string, id string) string {
	if name, ok := names[id]; ok {
		return name
	}
	return id
}

// checkInputNames refuses an input_names key that is not an entry of input. who names the node, and the reviewer.
func checkInputNames(file, who string, names map[string]string, input []string) error {
	for _, key := range slices.Sorted(maps.Keys(names)) {
		if !slices.Contains(input, key) {
			return fmt.Errorf("%s: %s: input_names key %s is not an entry of its input", file, who, key)
		}
	}
	return nil
}

// ReviewNode returns the review node of a fanout's body, the second of its two nodes, and false when the body holds
// none. Whether it runs is ReviewRounds.
func (n Node) ReviewNode() (Node, bool) {
	if n.Kind != KindFanout || len(n.Body) != 2 {
		return Node{}, false
	}
	return n.Body[1], true
}

// SessionKey names the sessions of reviewer r of loop n in the ledger, the transcripts and a script.
func (n Node) SessionKey(r Reviewer) string { return n.ID + "-" + r.ID }

// Duration is a time.Duration written as "30s", "10m" or "1h".
type Duration time.Duration

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := time.ParseDuration(n.Value)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// All returns every node of the graph, the nodes of a foreach body after the foreach node itself, in the
// order they are written. It is for what applies to every node, such as the roles and skills the graph
// names.
func (g *Graph) All() []Node {
	var out []Node
	for _, n := range g.Nodes {
		out = append(out, n)
		out = append(out, n.Body...)
	}
	return out
}

// Index returns the position of the node with the given id, or -1.
func (g *Graph) Index(id string) int {
	for i, n := range g.Nodes {
		if n.ID == id {
			return i
		}
	}
	return -1
}

// LoadGraph reads and parses a graph.yaml file.
func LoadGraph(path string) (*Graph, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseGraph(path, data)
}

// ParseGraph parses graph.yaml. Ids must be unique across the graph, prompt files must stay inside the
// realm, merge and pointer nodes must name a child repo, and every gate gets the node its rejection
// re-runs: the agent or loop node it names, which must come before it in its own scope (the graph, or
// one foreach body), or else the nearest one before it. A rejection's reason is input for an agent, so
// it never re-runs an exec node, which would drop it. A loop's attempts default to DefaultAttempts, and
// the scenarios_timeout of a loop with scenarios: true to DefaultScenariosTimeout; its reviewers' ids are
// unique, and a reviewer's session key (the loop's id, a dash and the reviewer's id) never equals a node's
// id. A grade node is the last node of the graph, because it runs after every
// sandbox has stopped, except for read-only or scratch agents that return the retro (ygg.retro/v1). A foreach node's body is checked as a graph of its own, in which a node
// names no repo: the task's leaf is its repo. A fanout's body is one scratch agent and, after it, at most one
// review node, and its reviews (0 to MaxReviews) becomes ReviewRounds (checkFanoutBody). render is RenderSkip or
// absent, only on a fanout that assembles ygg.ui/v1, and never on one that reviews (ReviewRounds above 0). Last,
// CheckTypes checks that every node's inputs and outputs type-check. It puts the choice of roles at each step, and
// refuses a choice that the file writes at a step itself.
func ParseGraph(file string, data []byte) (*Graph, error) {
	if err := refuseWrittenChoice(file, data); err != nil {
		return nil, err
	}
	return ParseRunGraph(file, data)
}

// ParseRunGraph is ParseGraph for the graph.yaml that a run keeps. That is a graph pack's, or one that the resolver made,
// with the choice written at each step.
func ParseRunGraph(file string, data []byte) (*Graph, error) {
	var g Graph
	if err := refuseNewerSchema(file, data); err != nil {
		return nil, err
	}
	if err := refuseStrayKeys(file, data); err != nil {
		return nil, err
	}
	if err := parseYAML(file, "graph.schema.json", data, &g); err != nil {
		return nil, err
	}
	c := &graphCheck{file: file, seen: map[string]bool{}, keys: map[string]string{}}
	if err := c.scope(g.Nodes, false); err != nil {
		return nil, err
	}
	for i, n := range g.Nodes {
		if n.Kind != KindGrade {
			continue
		}
		for _, m := range g.Nodes[i+1:] {
			if !mayFollowGrade(m) {
				return nil, fmt.Errorf("%s: node %s: a grade node must be the last node of the graph and there is one at most: grading starts only after every sandbox has stopped; only a read-only or scratch agent that outputs %s may follow it, and %s is not one", file, n.ID, ContractRetro, m.ID)
			}
		}
	}
	for key, loop := range c.keys {
		if c.seen[key] {
			return nil, fmt.Errorf("%s: loop %s: a reviewer's session key %q is also a node id", file, loop, key)
		}
	}
	if err := g.CheckTypes(); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := g.choose(); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	g.file = filepath.Base(file)
	return &g, nil
}

// choose puts the choice of the graph's roles at each step, and refuses a role that no step has. A choice that stands at
// a step already is held to what a role's is.
func (g *Graph) choose() error {
	if err := checkRoles(g.Roles); err != nil {
		return err
	}
	used := map[string]bool{}
	set := func(at **Chosen, step, role string) error {
		if *at != nil {
			if len(g.Roles) > 0 {
				return fmt.Errorf("%s holds a choice, and the graph holds roles: a graph that a run keeps has one of the two", step)
			}
			if err := (*at).check(); err != nil {
				return fmt.Errorf("%s: choice.%w", step, err)
			}
			return nil
		}
		if c, ok := g.Roles[role]; ok {
			*at, used[role] = &Chosen{Choice: c, Graph: g.Name}, true
		}
		return nil
	}
	var walk func(nodes []Node) error
	walk = func(nodes []Node) error {
		for i := range nodes {
			n := &nodes[i]
			if err := set(&n.Choice, n.ID, n.Role); err != nil {
				return err
			}
			for j := range n.Reviewers {
				r := &n.Reviewers[j]
				if err := set(&r.Choice, n.SessionKey(*r), r.Role); err != nil {
					return err
				}
			}
			if err := walk(n.Body); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(g.Nodes); err != nil {
		return err
	}
	for _, role := range sortedKeys(g.Roles) {
		if !used[role] {
			return fmt.Errorf("roles.%s: no step of the graph has this role", role)
		}
	}
	return nil
}

// checkRoles holds the roles of a graph, or of a graph part, to what the schema cannot say.
func checkRoles(roles map[string]Choice) error {
	for _, role := range sortedKeys(roles) {
		if err := roles[role].check(); err != nil {
			return fmt.Errorf("roles.%s.%w", role, err)
		}
	}
	return nil
}

// refuseWrittenChoice refuses a choice at a node or a reviewer of a graph that a person wrote.
func refuseWrittenChoice(file string, data []byte) error {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return err
	}
	var walk func(v any) error
	walk = func(v any) error {
		n, _ := v.(map[string]any) // the graph, a node or a reviewer
		// Without an id it is no node: the schema refuses it.
		id, named := n["id"].(string)
		if _, has := n["choice"]; has && named {
			return fmt.Errorf("%s: %s: a choice at a step is written by the resolver alone; say which agent and model a role has in the graph's roles", file, id)
		}
		for _, key := range []string{"nodes", "reviewers"} {
			list, _ := n[key].([]any)
			for _, m := range list {
				if err := walk(m); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(doc)
}

// mayFollowGrade reports whether n may come after the grade node: the retrospective, an agent that sees the
// run record and returns the retro, and only reads or works in a scratch workspace.
func mayFollowGrade(n Node) bool {
	return n.Kind == KindAgent && (n.ReadOnly || n.Scratch) && n.Output == string(ContractRetro)
}

// refuseNewerSchema refuses a graph that states a schema above GraphSchema, before the JSON schema runs: a
// graph of a newer schema uses what this one does not know, and the reason is the version, not a dump of
// every field it fails on. It refuses schema 1 too, which declares no node's input and output.
func refuseNewerSchema(file string, data []byte) error {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return err
	}
	top, _ := doc.(map[string]any)
	if n, ok := top["schema"].(json.Number); ok {
		if v, err := n.Int64(); err == nil && v == 1 {
			return fmt.Errorf("%s: this graph was written for schema 1; declare each node's input and output (change typed-boundaries)", file)
		} else if err == nil && v > GraphSchema {
			return fmt.Errorf("%s: the graph needs graph schema %d, and this Gungnir reads schema %d at most", file, v, GraphSchema)
		}
	}
	return nil
}

// partsBelong is the reason for the key parts on a node of another kind.
const partsBelong = "parts belongs to a tasks node, which reads the plan"

// createsBelong is the reason for the key creates on a node of another kind.
const createsBelong = "creates belongs to an init node, the only one that creates repositories"

// refuseStrayKeys refuses render on a node that is no fanout, parts on a node that is no tasks node, creates on a node that is
// no init node, and scenarios_timeout on a node that is no loop with scenarios: true, before the JSON schema runs. The schema refuses the keys there too, but its reason is one line
// among those of every kind of node the node is not. A node with no id or no kind is left to the schema.
func refuseStrayKeys(file string, data []byte) error {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return err
	}
	var walk func(v any) error
	walk = func(v any) error {
		n, _ := v.(map[string]any) // the graph, or a node
		id, named := n["id"].(string)
		kind, _ := n["kind"].(string)
		if _, has := n["render"]; has && named && kind != "" && kind != string(KindFanout) {
			return fmt.Errorf("%s: node %s: %s; its kind is %s", file, id, renderBelongs, kind)
		}
		if _, has := n["parts"]; has && named && kind != "" && kind != string(KindTasks) {
			return fmt.Errorf("%s: node %s: %s; its kind is %s", file, id, partsBelong, kind)
		}
		if _, has := n["creates"]; has && named && kind != "" && kind != string(KindInit) {
			return fmt.Errorf("%s: node %s: %s; its kind is %s", file, id, createsBelong, kind)
		}
		if _, has := n["scenarios_timeout"]; has && named && kind != "" {
			if why := strayOnNode(n, kind); why != "" {
				return fmt.Errorf("%s: node %s: %s; this one is %s", file, id, scenariosTimeoutOnNode, why)
			}
		}
		body, _ := n["nodes"].([]any)
		for _, m := range body {
			if err := walk(m); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(doc)
}

// The reasons for a scenarios_timeout on a node, and on a loop part, that runs no scenarios.
const (
	scenariosTimeoutOnNode = "scenarios_timeout bounds the scenarios rung, so only a loop of the task's leaf with scenarios: true takes it"
	scenariosTimeoutOnLoop = "scenarios_timeout bounds the scenarios rung, so only a loop with scenarios: true takes it"
)

// strayOnNode says why node n of the kind given, as decoded, may not write scenarios_timeout: it is no loop, a loop
// of no task's leaf, or a loop without scenarios: true. It is "" for a leaf loop with scenarios: true.
func strayOnNode(n map[string]any, kind string) string {
	switch {
	case kind != string(KindLoop):
		return article(kind)
	case n["realm"] != RealmLeaf:
		return "a loop with no realm: " + RealmLeaf
	case n["scenarios"] != true:
		return "a loop " + withScenarios(n)
	}
	return ""
}

// withScenarios says what n, as decoded, writes of scenarios; "" for scenarios: true.
func withScenarios(n map[string]any) string {
	switch v, ok := n["scenarios"]; {
	case !ok:
		return "with no scenarios key"
	case v != true:
		return fmt.Sprintf("with scenarios: %v", v)
	}
	return ""
}

// article puts a or an before a word.
func article(w string) string {
	if w != "" && strings.ContainsRune("aeiou", rune(w[0])) {
		return "an " + w
	}
	return "a " + w
}

// Rechecks is the node's recheck: RecheckAlways when the node does not set it.
func (n Node) Rechecks() Recheck {
	if n.Recheck == "" {
		return RecheckAlways
	}
	return n.Recheck
}

// graphCheck holds what ParseGraph learns across scopes: every node id, and the reviewer session keys.
type graphCheck struct {
	file string
	seen map[string]bool   // node ids of the whole graph, bodies included
	keys map[string]string // reviewer session key: the loop that owns it
}

// scope checks the nodes of the graph, or of one foreach body.
func (c *graphCheck) scope(nodes []Node, body bool) error {
	file := c.file
	at := map[string]int{} // node id: its position in this scope
	for i := range nodes {
		n := &nodes[i]
		if c.seen[n.ID] {
			return fmt.Errorf("%s: node id %q is used twice", file, n.ID)
		}
		c.seen[n.ID] = true
		at[n.ID] = i
		if err := checkNodeAlone(file, n, c.keys); err != nil {
			return err
		}
		if err := c.stage(n, nodes[:i]); err != nil {
			return err
		}
		if n.BackTo != "" {
			if j, ok := at[n.BackTo]; !ok || j >= i || (nodes[j].Kind != KindAgent && nodes[j].Kind != KindLoop) {
				return fmt.Errorf("%s: node %s goes back to %q, which must be an agent or loop node before it", file, n.ID, n.BackTo)
			}
			if n.Returns == 0 {
				n.Returns = DefaultReturns
			}
		}
		if n.Kind == KindForeach {
			if err := c.scope(n.Body, true); err != nil {
				return err
			}
		}
		if n.Kind == KindFanout {
			if err := c.scope(n.Body, false); err != nil {
				return err
			}
		}
		if n.Kind != KindGate {
			continue
		}
		if n.Reruns == "" {
			for j := i - 1; j >= 0 && n.Reruns == ""; j-- {
				if k := nodes[j].Kind; k == KindAgent || k == KindLoop {
					n.Reruns = nodes[j].ID
				}
			}
			if n.Reruns == "" {
				return fmt.Errorf("%s: gate %s has no agent or loop node before it to re-run when rejected", file, n.ID)
			}
			continue
		}
		j, ok := at[n.Reruns]
		if !ok || j == i || (nodes[j].Kind != KindAgent && nodes[j].Kind != KindLoop) {
			return fmt.Errorf("%s: gate %s re-runs %q, which must be an agent or loop node before it", file, n.ID, n.Reruns)
		}
	}
	return nil
}

// checkNodeAlone checks what one node holds on its own, before stage: its prompt paths, its input_names, a loop's
// reviewers (checkLoop, which records their session keys in keys), the repo of a merge or a pointer and the
// generated files. A graph part runs it on each inline node too (ParseGraphPart).
func checkNodeAlone(file string, n *Node, keys map[string]string) error {
	leafLoop := n.Kind == KindLoop && n.RealmFrom == RealmLeaf
	if (n.Kind == KindAgent || n.Kind == KindLoop) && !leafLoop && !filepath.IsLocal(n.Prompt) {
		return fmt.Errorf("%s: node %s: prompt %q must be a path inside the realm", file, n.ID, n.Prompt)
	}
	input := n.Input
	if n.Reviews != "" {
		input = append(slices.Clone(input), n.Reviews)
	}
	if err := checkInputNames(file, "node "+n.ID, n.InputNames, input); err != nil {
		return err
	}
	if n.Kind == KindLoop {
		if err := checkLoop(file, n, keys); err != nil {
			return err
		}
	}
	if (n.Kind == KindMerge || n.Kind == KindPointer) && n.Repo == "." {
		return fmt.Errorf("%s: node %s: repo must be a child of the project, not the project itself", file, n.ID)
	}
	for _, f := range n.Generated {
		if !filepath.IsLocal(f) {
			return fmt.Errorf("%s: node %s: generated file %q must be a path inside the umbrella", file, n.ID, f)
		}
	}
	return nil
}

// stage checks the nodes that work on documents and the project, not on a leaf: a scratch agent, and
// publish, tasks and init. before holds the nodes of the scope ahead of n. What needs no other node is
// stageAlone's; stage runs it at the point of each kind's checks where it always has.
func (c *graphCheck) stage(n *Node, before []Node) error {
	file := c.file
	switch n.Kind {
	case KindAgent:
		if err := stageAlone(file, n, true); err != nil {
			return err
		}
		if n.Reviews != "" && !slices.ContainsFunc(before, func(m Node) bool { return m.ID == n.Reviews && m.Kind == KindAgent && m.Scratch }) {
			return fmt.Errorf("%s: node %s reviews %q, which must be a scratch agent node before it", file, n.ID, n.Reviews)
		}
	case KindFanout:
		if !slices.ContainsFunc(before, func(m Node) bool { return m.ID == n.Over && m.Kind == KindAgent }) {
			return fmt.Errorf("%s: node %s: over %q must be an agent node before it, whose output holds the list", file, n.ID, n.Over)
		}
		return stageAlone(file, n, true)
	case KindPublish:
		src := slices.IndexFunc(before, func(m Node) bool {
			return m.ID == n.From && ((m.Kind == KindAgent && m.Scratch) || m.Kind == KindFanout)
		})
		if src < 0 {
			return fmt.Errorf("%s: node %s publishes the output of %q, which must be a scratch agent node before it (or a fanout)", file, n.ID, n.From)
		}
		if m := before[src]; m.Kind == KindFanout && m.Assemble != string(ContractUI) {
			return fmt.Errorf("%s: node %s publishes the fanout %q, which assembles %s: only a fanout that assembles %s can be published", file, n.ID, n.From, m.Assemble, ContractUI)
		}
		return stageAlone(file, n, true)
	case KindGate:
		if err := stageAlone(file, n, true); err != nil {
			return err
		}
		if n.DeviationFrom == "" {
			break
		}
		if !slices.ContainsFunc(before, func(m Node) bool {
			return m.ID == n.DeviationFrom && m.Kind == KindAgent && m.Scratch && m.Reviews != ""
		}) {
			return fmt.Errorf("%s: node %s: deviation_from %q must be a scratch reviewer (an agent with reviews) before it", file, n.ID, n.DeviationFrom)
		}
	case KindTasks, KindInit:
		return stageAlone(file, n, true)
	}
	return nil
}

// stageAlone holds the checks of stage that need no other node: a scratch agent's repo, read_only and reviews; a
// fanout's assemble, render and, when body is true, its body (checkFanoutBody), with its defaults; a publish
// node's to; a gate that is Odin's own (part-done), and its deviation_from on the spec gate only; the paths of
// tasks and init. A graph part runs it on each inline node, with body false when a fanout's body holds a use, which
// only the resolver can check.
func stageAlone(file string, n *Node, body bool) error {
	switch n.Kind {
	case KindAgent:
		switch {
		case n.Scratch && n.Repo != "":
			return fmt.Errorf("%s: node %s: a scratch agent names no repo; it works in a workspace of its own", file, n.ID)
		case n.Scratch && n.ReadOnly:
			return fmt.Errorf("%s: node %s: a scratch agent writes its output to out/, so it can't be read-only", file, n.ID)
		case !n.Scratch && n.Reviews != "":
			return fmt.Errorf("%s: node %s: only a scratch agent reviews another scratch agent's output", file, n.ID)
		}
	case KindFanout:
		if !slices.Contains(Contracts(), Contract(n.Assemble)) {
			return fmt.Errorf("%s: node %s: assemble %q is not a contract", file, n.ID, n.Assemble)
		}
		if n.Render != "" && n.Assemble != string(ContractUI) {
			return fmt.Errorf("%s: node %s: %s; this one assembles %s", file, n.ID, renderBelongs, n.Assemble)
		}
		if !body {
			return nil
		}
		if err := checkFanoutBody(file, n); err != nil {
			return err
		}
		if review, _ := n.ReviewNode(); n.Render != "" && n.ReviewRounds > 0 {
			return fmt.Errorf("%s: node %s: render: %s draws no picture, and the review node %s judges the pictures of the rendered check: set reviews: 0 or drop render: %s", file, n.ID, n.Render, review.ID, n.Render)
		}
		if n.Parallel == 0 {
			n.Parallel = 1
		}
		if n.Attempts == 0 {
			n.Attempts = DefaultAttempts
		}
		n.Output = n.Assemble
	case KindPublish:
		if n.To == "." || !projectPath(n.To) {
			return fmt.Errorf("%s: node %s: to %q must be a folder of the project (not the project itself, .git or .factory)", file, n.ID, n.To)
		}
	case KindGate:
		if n.Gate == gungnir.GatePartDone {
			return fmt.Errorf("%s: node %s: Odin stops at %s by itself, between the parts of a plan, so no graph places it", file, n.ID, n.Gate)
		}
		if n.DeviationFrom != "" && n.Gate != gungnir.GateSpec {
			return fmt.Errorf("%s: node %s: deviation_from belongs to the spec gate, not %s", file, n.ID, n.Gate)
		}
	case KindTasks, KindInit:
		if n.Kind == KindInit && !projectPath(n.From) {
			return fmt.Errorf("%s: node %s: from %q must be a path inside the project, outside .git and .factory", file, n.ID, n.From)
		}
		if n.Leaves != "" && !projectPath(n.Leaves) {
			return fmt.Errorf("%s: node %s: leaves %q must be a path inside the project, outside .git and .factory", file, n.ID, n.Leaves)
		}
	}
	return nil
}

// checkFanoutBody checks the body of a fanout and its reviews. The body is the item's node, one scratch agent, and
// after it at most one review node: a scratch agent whose output is ygg.ui-review/v1. reviews is a whole number
// from 0 to MaxReviews, and above 0 only when the body holds a review node. It moves the number to ReviewRounds.
func checkFanoutBody(file string, n *Node) error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%s: node %s: %s", file, n.ID, fmt.Sprintf(format, args...))
	}
	scratch := func(m Node) bool { return m.Kind == KindAgent && m.Scratch }
	if len(n.Body) > 2 {
		return fail("the body of a fanout holds one scratch agent node and, after it, at most one review node; it holds %d nodes", len(n.Body))
	}
	if len(n.Body) == 0 || !scratch(n.Body[0]) {
		return fail("the body of a fanout must start with one scratch agent node, which runs for each item")
	}
	if item := n.Body[0]; item.Output == string(ContractUIReview) {
		return fail("the body node %s outputs %s, so it is a review node: it must be the last of the two nodes of the body, after the node whose answer it reviews", item.ID, ContractUIReview)
	}
	review, reviewed := n.ReviewNode()
	switch {
	case !reviewed:
	case !scratch(review):
		return fail("the review node %s of the body must be a scratch agent node", review.ID)
	case review.Output != string(ContractUIReview):
		return fail("the second node of the body, %s, is the review node: its output must be %s, not %s", review.ID, ContractUIReview, outputName(review.Output))
	case review.Reviews != "":
		return fail("the review node %s reads the answer of %s through its input; it sets no reviews", review.ID, n.Body[0].ID)
	}
	rounds := 0
	if n.Reviews != "" {
		v, err := strconv.Atoi(n.Reviews)
		if err != nil || v < 0 || v > MaxReviews {
			return fail("reviews %q must be a whole number from 0 to %d", n.Reviews, MaxReviews)
		}
		rounds = v
	} else if reviewed {
		rounds = DefaultReviews
	}
	if rounds > 0 && !reviewed {
		return fail("reviews %d needs a review node in the body: a scratch agent, after the item's node, whose output is %s", rounds, ContractUIReview)
	}
	n.Reviews, n.ReviewRounds = "", rounds
	return nil
}

// projectPath reports whether p is a path inside a project that a run may read or write: relative,
// without ".." and not inside .git or .factory, which are Odin's.
func projectPath(p string) bool {
	if !filepath.IsLocal(p) {
		return false
	}
	first, _, _ := strings.Cut(filepath.ToSlash(filepath.Clean(p)), "/")
	return first != ".git" && first != ".factory"
}

// checkLoop checks a loop node's attempts and reviewers, and records its reviewers' session keys. A loop that runs
// the scenarios takes DefaultScenariosTimeout when its scenarios_timeout is unset: the schema refuses a written zero
// or less, so zero is unset, and refuseStrayKeys refuses the key on any other node.
func checkLoop(file string, n *Node, keys map[string]string) error {
	if n.Attempts == 0 {
		n.Attempts = DefaultAttempts
	}
	if n.Scenarios && n.ScenariosTimeout == 0 {
		n.ScenariosTimeout = DefaultScenariosTimeout
	}
	seen := map[string]bool{}
	for _, r := range n.Reviewers {
		if seen[r.ID] {
			return fmt.Errorf("%s: loop %s: reviewer id %q is used twice", file, n.ID, r.ID)
		}
		seen[r.ID] = true
		if slices.Contains(n.Checks, r.ID) {
			return fmt.Errorf("%s: loop %s: reviewer id %q is also the name of a check of this loop", file, n.ID, r.ID)
		}
		if !filepath.IsLocal(r.Prompt) {
			return fmt.Errorf("%s: loop %s: reviewer %s: prompt %q must be a path inside the realm", file, n.ID, r.ID, r.Prompt)
		}
		if err := checkInputNames(file, fmt.Sprintf("node %s, reviewer %s", n.ID, r.ID), r.InputNames, r.Input); err != nil {
			return err
		}
		key := n.SessionKey(r)
		if other, dup := keys[key]; dup {
			return fmt.Errorf("%s: loop %s: reviewer session key %q is also loop %s's", file, n.ID, key, other)
		}
		keys[key] = n.ID
	}
	return nil
}
