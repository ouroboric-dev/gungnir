package schema

import (
	"encoding/json"
	"maps"
)

// The words of the graph contract (change graph-editor, GE-T15): one sentence for each node kind, each key of a
// node or a reviewer, each built-in source and each contract. The graph editor's page shows them to the person who
// reads a graph, so the words and the rules have one source. A sentence of the first three is one line of plain
// text of at most 200 characters; it says what the thing does in a run, and it names no person. A test walks
// graph.schema.json, BuiltinSources() and Contracts(), and fails for a name with no sentence.

// aboutKinds holds the sentence of each node kind, and of a loop's reviewer.
var aboutKinds = map[string]string{
	string(KindExec):    "Runs a command in a repo of the project.",
	string(KindAgent):   "Runs one agent session, which returns one contract.",
	string(KindGate):    "A point where a person approves or rejects the work; the factory's mode and settings decide whether the run stops here or passes.",
	string(KindMerge):   "Lands a leaf's run branch on its main branch, after the merge gate brings it up to date and runs the checks again.",
	string(KindPointer): "Moves a leaf's pointer in its parent umbrella, one level, after the checks of that level pass.",
	string(KindLoop):    "Runs an implementer, then the checks and the reviewers, and tries again with what failed; after a set number of attempts it escalates.",
	string(KindForeach): "Repeats its body for every ready task of the plan, in the leaf the task names.",
	string(KindFanout):  "Runs its scratch agent once for each item of an earlier agent's list, and its review node after it when the body holds one; Odin joins the answers into one contract.",
	string(KindPublish): "Odin copies the output of a scratch agent, or of a fanout, into a folder of the project and commits it.",
	string(KindTasks):   "Odin reads the plan, checks that every task is ready and writes features.json.",
	string(KindInit):    "Odin makes the leaves that the leaves file names part of the run. It creates those that the project lacks, from the template of their realm, only when the node says creates.",
	string(KindGrade):   "Odin stops every sandbox, then grades the product against the hidden suite.",
	KindReviewer:        "A read-only agent that reviews each attempt of its loop once the checks pass, and reports typed findings.",
}

// aboutFields holds the sentence of each key that graph.schema.json allows on a node or on a reviewer. A key that
// several kinds take has one sentence, true for each of them.
var aboutFields = map[string]string{
	"id":                "The name of the node or the reviewer: a node's is unique in the graph, a reviewer's in its loop.",
	"kind":              "What the node does: one of the node kinds.",
	"run":               "The command that the node runs, as a list of its words, with no shell.",
	"repo":              "The repo of the project that the node works on, as a path from the project; a dot is the project umbrella.",
	"timeout":           "The longest time one session or one command of the node may run, such as 30s, 10m or 1h.",
	"role":              "The role that gives the session its agent and its model: from the roles of the graph, or from factory.yaml where the graph does not say.",
	"choice":            "In the graph that a run keeps, the agent and the model that a graph chose for the session; no person writes it, since the roles of a graph say it.",
	"agent":             "In a choice, the agent of the session, by the name of its adapter.",
	"model":             "In a choice, the model of the session, by its common name, which says nothing of who serves it.",
	"reasoning":         "In a choice, the reasoning effort of the session: low, medium, high or off; the highest that the model lists when unset.",
	"graph":             "In a choice, the graph that made it.",
	"prompt":            "The prompt file of the session, as a path from the folder of the graph.",
	"read_only":         "The session gets tools to read and to search only, and no shell.",
	"max_turns":         "The most turns one session may take; a session that reaches it before it hands back its answer ends as failed.",
	"max_tokens":        "The most tokens one session may use, input plus output without cache reads; a session that passes it is stopped as failed, and 0 is no limit.",
	"skills":            "The skills loaded into the session's prompt, by name.",
	"input":             "What the session's prompt is built from: each entry is an earlier node, which stands for its output, or a built-in source.",
	"unbound":           "The input names of the used part that the graph leaves unbound on purpose; the session reads none, and Odin tells the agent the graph gives none.",
	"input_names":       "For an input of the session, the name its prompt uses for it, when a resolved graph gave the input another id.",
	"output":            "The one contract that the session returns.",
	"scratch":           "The agent works in a scratch workspace of its own, not in a leaf, and writes its documents to its out folder.",
	"when":              "A condition for the node to run: on an agent, ui-realm runs it only when the spec among its inputs names a leaf of a UI realm; on a loop, last-task runs it for the last task of a leaf.",
	"full":              "A loop's checks run in full on the last task of a leaf (last) or on every task (task); every attempt when unset.",
	"checks_first":      "A loop runs its checks before its first agent session; false when unset.",
	"reviews":           "On an agent, the earlier scratch agent whose output it reviews; on a fanout, the most times one item is reviewed: 2 when unset with a review node, and 0 for no review.",
	"gate":              "Which approval point this is, such as design, plan or merge; the factory's mode and settings say whether the run stops at it.",
	"reruns":            "The agent or loop node that a rejection at this gate runs again; when unset, the nearest one before the gate.",
	"deviation_from":    "On the spec gate, the scratch reviewer whose output says whether the spec deviates from the design; a deviation stops the run at this gate.",
	"checks":            "The checks of the pack that the node runs in the leaf, by name; a loop runs them in order after each attempt.",
	"attempts":          "How many attempts a loop makes before it escalates, or a fanout makes for one item in one run of the node; 3 when unset.",
	"reviewers":         "The read-only agents that review each attempt of the loop once its checks pass, in order.",
	"acceptance":        "The checks of the pack that a pointer node runs in the parent umbrella of the leaf, by name.",
	"generated":         "The generated files of the parent umbrella that the pointer move commits, under the shrink guard, which refuses a generated file that lost too much of what it had.",
	"recheck":           "Whether the node runs its checks again on a commit whose checks passed in the run: always, the default, runs them all; changed does not while what they read is the same.",
	"back_to":           "The earlier agent or loop node that a refusal of this node sends the run back into, with the refusal as its input.",
	"returns":           "How many times a refusal may send the run back into the node of back_to: from 1 to 5, and 2 when the node sets back_to and not this.",
	"from":              "What the node reads: on a publish node, the node whose output it publishes; on a tasks node, the node whose output is the plan; on an init node, the leaves file.",
	"to":                "The folder of the project that the published files go to.",
	"layout":            "Where a publish node's files go: docs, the default, or change, the change folder of the proposal the graph made.",
	"leaves":            "The leaves file of the spec stage: a task may name one of its leaves as its layer, as well as a leaf the project has.",
	"parts":             "With the value true, a plan that changes more than one repository must say its parts: one for each repository, and what each needs of another.",
	"creates":           "With the value true, the node creates the repositories that the leaves file names and the project lacks, for a graph that builds new software; without it, Odin refuses such a leaves file.",
	"over":              "What the body runs for: on a foreach, always tasks, the ready tasks of the plan; on a fanout, the earlier agent node whose output holds the list.",
	"nodes":             "The body of the node: the nodes a foreach runs for each task, or the scratch agent a fanout runs for each item and, after it, at most one review node.",
	"assemble":          "The contract that Odin joins the answers of the sessions into; it is the output of the node.",
	"parallel":          "How many sessions of the fanout run at the same time; 1 when unset.",
	"render":            "With the value skip, Odin draws no prototype, so the rendered check does not run and the static rules still hold; for a realm with no pinned browser.",
	"realm":             "With the value leaf, the realm of the task's leaf gives a loop its prompt and the node its checks.",
	"scenarios":         "With the value true, a loop of the task's leaf runs the scenarios that are due after the leaf's checks and before the reviewers.",
	"scenarios_timeout": "The longest time the scenarios of a loop with scenarios true may run, such as 20m; 15m when unset.",
}

// aboutSources holds the sentence of each built-in source of BuiltinSources().
var aboutSources = map[string]string{
	SourceBrief:        "The operator's brief for the run.",
	SourceDecisions:    "The decisions and the answers that a person gave at the gates of the run so far.",
	SourceTask:         "The task that the body of a foreach works on.",
	SourceChange:       "The diff of the task: what changed in the leaf from the start of the loop to this attempt.",
	SourceOpenFindings: "The findings that are still open against the task.",
	SourceCheckResults: "The results of the checks that the loop ran.",
	SourceRejection:    "A person's rejection at a gate, with its reason and its decisions; in a fanout, also the findings of a review that holds an item.",
	SourceRefusal:      "The reason the factory refused the work: at the readiness check, a merge, a pointer move or the owner-decision check.",
	SourceRecord:       "The record of the run, which only a node after the grade may read.",
	SourceDate:         "Today's date, which Odin gives, so a session does not read the clock for it.",
	SourceDesignInput:  "The design input of the run, which Odin copies into the workspace of a scratch session.",
	SourceScreens:      "The captured pictures of the screens of the task, for a loop and its reviewers.",
	SourceEarlierUI:    "The screens and the components of the earlier UI designs of the project, for a scratch agent.",
	SourceRealmRules:   "The rules of the realms of the run: for each realm its name, its version and the AGENTS.md of its template, for a scratch agent.",
	SourceResources:    "The files that the operator gives the run, such as page briefs, reference documents and the company's rules, as reference data.",
	SourceProject:      "A copy of the project's committed files, for a scratch agent to read.",
	SourceAPIContract:  "The contract of the leaf that the task's leaf consumes, as the project records it, which Odin copies into the leaf for a loop and its reviewers.",

	SourceMergedFiles:   "The files that the part of the task needs of another repository, as they were merged there, for a loop and its reviewers.",
	SourceScenarios:     "The feature files of the scenarios that the task names, and the ids of those that will run, for a loop and its reviewers.",
	SourceScenarioSteps: "The step patterns of the web leaf's realm, which every step of a scenario must match, for the step that writes the scenarios.",
}

// About returns the words whole, as a store carries them (GraphStore.About): the sentence of every node kind and of
// KindReviewer, of every key of a node or a reviewer, of every built-in source, and the description of every
// contract that has one. The maps are the caller's own.
func About() GraphStoreAbout {
	contracts := map[string]string{}
	for _, c := range Contracts() {
		if s := AboutContract(c); s != "" {
			contracts[string(c)] = s
		}
	}
	return GraphStoreAbout{
		Kinds:     maps.Clone(aboutKinds),
		Fields:    maps.Clone(aboutFields),
		Sources:   maps.Clone(aboutSources),
		Contracts: contracts,
	}
}

// AboutKind returns the sentence that says what a node of the kind does in a run: a NodeKind, or KindReviewer. It
// returns "" for a kind it does not know.
func AboutKind(kind string) string { return aboutKinds[kind] }

// AboutField returns the sentence that says what a key of a node or of a reviewer does, for every kind that takes
// the key. It returns "" for a key that graph.schema.json does not allow there.
func AboutField(key string) string { return aboutFields[key] }

// AboutSource returns the sentence that says what a built-in source of input holds. It returns "" for a name that
// is not one of BuiltinSources().
func AboutSource(name string) string { return aboutSources[name] }

// AboutContract returns the description of the contract's embedded schema file, whole and unchanged: it is as long
// as the schema makes it. It returns "" for a contract with no schema file and for one it does not know.
func AboutContract(c Contract) string {
	name, ok := c.SchemaFile()
	if !ok {
		return ""
	}
	raw, err := files.ReadFile(name)
	if err != nil {
		return ""
	}
	var doc struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return doc.Description
}
