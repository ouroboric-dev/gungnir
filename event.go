package gungnir

import "time"

// LedgerSchema names the ledger line format. A breaking change gets a new version.
const LedgerSchema = "ygg.ledger/v1"

// EventName is what a ledger line records (spec §10.1).
type EventName string

const (
	EventRunStarted      EventName = "run_started"
	EventRunResumed      EventName = "run_resumed"
	EventRunFinished     EventName = "run_finished"
	EventRunFailed       EventName = "run_failed"
	EventNodeStarted     EventName = "node_started"
	EventNodeFinished    EventName = "node_finished"
	EventNodeFailed      EventName = "node_failed"
	EventCheckResult     EventName = "check_result"
	EventGatePending     EventName = "gate_pending"
	EventGateApproved    EventName = "gate_approved"
	EventGateRejected    EventName = "gate_rejected"
	EventGateAutoPassed  EventName = "gate_auto_passed"
	EventLoopAttempt     EventName = "loop_attempt"
	EventEscalation      EventName = "escalation"
	EventRoutingLookup   EventName = "routing_lookup"
	EventBudgetWarning   EventName = "budget_warning"
	EventPolicyViolation EventName = "policy_violation"
	EventPointerMoved    EventName = "pointer_moved"
	EventModeChanged     EventName = "mode_changed"
	EventConfigChanged   EventName = "config_changed"
	EventRepoCreated     EventName = "repo_created" // a remote created a leaf (change remote-creates-repos)
	EventSandboxUp       EventName = "sandbox_up"   // a leaf's sandbox started (spec §6)
	EventSandboxDown     EventName = "sandbox_down" // a leaf's sandbox stopped

	EventRetry            EventName = "retry"             // a transient failure; the session runs again after a backoff (spec §12)
	EventRunPaused        EventName = "run_paused"        // the provider's quota is used up; the run waits, resumable (spec §12)
	EventFindingRaised    EventName = "finding_raised"    // a check or reviewer reported a finding (spec §4.6)
	EventFindingClosed    EventName = "finding_closed"    // its source confirmed the fix, with proof
	EventFindingReopened  EventName = "finding_reopened"  // a closed finding was reported again
	EventFindingOverruled EventName = "finding_overruled" // a dispute held: a named check passed and printed the test (change disputed-findings)

	EventRealmLoaded   EventName = "realm_loaded"   // a realm leaf was loaded at the version the project pins (change realm-leaf-naming)
	EventDocsPublished EventName = "docs_published" // Odin copied a scratch agent's documents into the project and committed them
	EventTasksReady    EventName = "tasks_ready"    // a plan's tasks passed the Definition of Ready and features.json was written
	EventNodeReturned  EventName = "node_returned"  // a refusal went back into an earlier node, as its input (spec §4.5)
	EventTaskStarted   EventName = "task_started"   // the first node of a task's shape began
	EventTaskDone      EventName = "task_done"      // the last node of a task's shape finished
	EventTaskBlocked   EventName = "task_blocked"   // an unattended run gave a task up and went on with the rest (spec §7.3)
	EventTaskRetried   EventName = "task_retried"   // the operator took a given-up task up again (ygg run retry); Note is the reason, Result the tasks now todo

	EventConformanceChecked EventName = "conformance_checked" // the design-conformance reviewer's verdict on a spec was read (spec §4.2)

	EventGradeStarted           EventName = "grade_started"            // the hidden suite began to run against a run's /app (spec §11)
	EventGradeFinished          EventName = "grade_finished"           // the suite ended and score.json was written
	EventGradeRefused           EventName = "grade_refused"            // grading was refused before anything was built, with a reason (GradeReason)
	EventRoutingIndexBuilt      EventName = "routing_index_built"      // a wiring or impact index was generated
	EventPointerContractChecked EventName = "pointer_contract_checked" // the pointer-contract gate judged a pointer move
	EventDepsChecked            EventName = "deps_checked"             // a realm's dependency policy was checked
	EventDepsBump               EventName = "deps_bump"                // ygg project deps bump ran a stage on a product

	EventDisputeIgnored EventName = "dispute_ignored" // an implementer's dispute of a finding could not be used (B-114); Note says why

	// The typed boundaries (change typed-boundaries). Node and Attempt say where; Note holds the contract and the first error.
	EventOutputRefused  EventName = "output_refused"  // a session's output broke its contract and went back for repair
	EventOutputRepaired EventName = "output_repaired" // a refused output was repaired in a repair session (T15)
	EventJudged         EventName = "judged"          // the operator scored a run or a task (ygg run score); Task is set for a task
	EventRetroWritten   EventName = "retro_written"   // the retrospective agent's output was read and stored in the record

	// A small request before the first session ended (change model-endpoints): one line for each model, place and effort asked,
	// with what all its tries used. Result is passed, the status that it failed with, or a word of the schema for the rest.
	EventSmallRequest EventName = "small_request"
)

// The parts of a plan that changes several repositories (change changes-across-repositories). Repository says which part.
// They tell the history: the run's own state, and not the ledger, says whether a part is merged.
const (
	EventPartDelivered EventName = "part_delivered" // the part's last task is over and its branch is in the operator's repository; Commit is the landed one
	EventPartMerged    EventName = "part_merged"    // a merge of the part was found, or a person named it (Login); Commit is the merged one
	EventPartLive      EventName = "part_live"      // a person said that what the plan names is live (Login)
)

// FindingOrigin says what raised a finding, so a metric can tell a reviewer's veto from a failed check.
type FindingOrigin string

const (
	OriginCheck  FindingOrigin = "check"  // a rung of the check ladder
	OriginReview FindingOrigin = "review" // one of the loop's reviewers
)

// Events returns every event name, in the order above.
func Events() []EventName {
	return []EventName{EventRunStarted, EventRunResumed, EventRunFinished, EventRunFailed,
		EventNodeStarted, EventNodeFinished, EventNodeFailed, EventCheckResult, EventGatePending,
		EventGateApproved, EventGateRejected, EventGateAutoPassed, EventLoopAttempt, EventEscalation,
		EventRoutingLookup, EventBudgetWarning, EventPolicyViolation, EventPointerMoved,
		EventModeChanged, EventConfigChanged, EventRepoCreated, EventSandboxUp, EventSandboxDown,
		EventRetry, EventRunPaused, EventFindingRaised, EventFindingClosed, EventFindingReopened, EventFindingOverruled,
		EventRealmLoaded, EventDocsPublished, EventTasksReady, EventNodeReturned, EventTaskStarted, EventTaskDone,
		EventTaskBlocked, EventTaskRetried, EventConformanceChecked, EventGradeStarted, EventGradeFinished, EventGradeRefused,
		EventRoutingIndexBuilt, EventPointerContractChecked, EventDepsChecked, EventDepsBump, EventDisputeIgnored,
		EventOutputRefused, EventOutputRepaired, EventJudged, EventRetroWritten, EventSmallRequest,
		EventPartDelivered, EventPartMerged, EventPartLive}
}

// Seen is what an answer at an approval point was bound to (change a-run-that-waits R3): the code that the answer
// carried, what the stop showed, and what the person gave. It holds no name of a person, an account or a machine.
type Seen struct {
	Code  string     `json:"code"`  // the stop's code, 8 hex digits
	Shown []SeenItem `json:"shown"` // what the stop recorded that it showed
	Given string     `json:"given"` // hex SHA-256 of what the person gave with the answer
}

// SeenItem is one thing a stop showed.
type SeenItem struct {
	Kind SeenKind `json:"kind"`
	Name string   `json:"name"` // a file's path, in the run folder or in the project, or a leaf's path; relative
	Hash string   `json:"hash"` // a file's hex SHA-256, or the leaf's commit, which alone may be 40 digits
}

// SeenKind says what a SeenItem is.
type SeenKind string

const (
	SeenGateFile SeenKind = "gate_file" // the gate file of the stop
	SeenOutput   SeenKind = "output"    // a typed output of a node since the last gate
	SeenFile     SeenKind = "file"      // a file such a node published
	SeenCommit   SeenKind = "commit"    // the commit of a leaf that the answer would land
)

// Event is one ledger line. Fields follow OpenTelemetry's GenAI attribute names (gen_ai.*) where
// one exists, so an OTel exporter is a mapping (spec §10.1); the rest use the ygg.* namespace.
type Event struct {
	Schema  string    `json:"schema"`
	Seq     int64     `json:"seq"` // 1 on the first line
	Time    time.Time `json:"time"`
	Run     string    `json:"ygg.run.id"`
	Node    string    `json:"ygg.node.id,omitempty"`
	Name    EventName `json:"event"`
	Attempt int       `json:"ygg.attempt,omitempty"`

	Role       string `json:"gen_ai.agent.name,omitempty"`    // the factory.yaml role
	Provider   string `json:"gen_ai.provider.name,omitempty"` // who served the model, in older ledgers: no adapter says it now
	Model      string `json:"gen_ai.request.model,omitempty"`
	Adapter    string `json:"ygg.agent.adapter,omitempty"`
	CLIVersion string `json:"ygg.agent.cli_version,omitempty"`

	// The place that served a session, all three or none: an older line and a scripted session have none. Model is then
	// the model's common name. No field of a line holds an address.
	Endpoint      string `json:"ygg.endpoint.name,omitempty"`
	EndpointModel string `json:"ygg.endpoint.model,omitempty"` // the endpoint's own name for the model
	Paid          *bool  `json:"ygg.endpoint.paid,omitempty"`  // a pointer, so an unpaid session is still written
	Effort        string `json:"ygg.effort,omitempty"`         // small_request: low, medium, high or off; absent when no effort was asked for

	InputTokens     int64   `json:"gen_ai.usage.input_tokens,omitempty"`
	OutputTokens    int64   `json:"gen_ai.usage.output_tokens,omitempty"`
	CacheReadTokens int64   `json:"gen_ai.usage.cache_read.input_tokens,omitempty"`
	Turns           int64   `json:"ygg.usage.turns,omitempty"`
	Compactions     int64   `json:"ygg.usage.compactions,omitempty"`
	CostUSD         float64 `json:"ygg.usage.cost_usd,omitempty"`
	CostEstimated   bool    `json:"ygg.usage.cost_estimated,omitempty"`

	DurationMS int64  `json:"ygg.duration_ms,omitempty"`
	Result     string `json:"ygg.result,omitempty"`
	Gate       string `json:"ygg.gate.name,omitempty"` // the gate node's id
	Note       string `json:"ygg.note,omitempty"`      // an approval note or a rejection reason
	Mode       Mode   `json:"ygg.mode,omitempty"`
	Looser     bool   `json:"ygg.mode.looser,omitempty"`
	ConfigHash string `json:"ygg.config.sha256,omitempty"`
	Commit     string `json:"ygg.ref.commit,omitempty"`
	GateFile   string `json:"ygg.ref.gate_file,omitempty"`
	Seen       *Seen  `json:"ygg.gate.seen,omitempty"` // gate_approved, gate_rejected, part_merged and part_live may hold it: what the answer was bound to

	FindingID       string `json:"ygg.finding.id,omitempty"`
	FindingSource   string `json:"ygg.finding.source,omitempty"`
	FindingSeverity string `json:"ygg.finding.severity,omitempty"`
	Realm           string `json:"ygg.realm.name,omitempty"`    // realm_loaded, repo_created: the realm leaf
	RealmVersion    string `json:"ygg.realm.version,omitempty"` // and the version it was loaded at
	Task            string `json:"ygg.task.id,omitempty"`       // the task a node works for, on every line of its shape

	// The lines of a part, and gate_approved at part-done. Login has a field of its own, and is not in Note, since no
	// report, record or published document may hold it.
	Repository string `json:"ygg.part.repository,omitempty"` // the part's repository, by its path in the project
	Login      string `json:"ygg.person.login,omitempty"`    // the login name of the person who answered

	FindingOrigin   FindingOrigin `json:"ygg.finding.origin,omitempty"`   // finding_* and dispute_ignored: a check or a reviewer
	FindingAttempts int           `json:"ygg.finding.attempts,omitempty"` // finding_closed: the loop attempts the finding took to close
	FindingReopens  int           `json:"ygg.finding.reopens,omitempty"`  // finding_closed, finding_reopened: how often it came back

	// grade_started, grade_finished, grade_refused (Task is the task graded)
	Suite       string      `json:"ygg.grade.suite,omitempty"`
	BriefSHA256 string      `json:"ygg.grade.brief_sha256,omitempty"`
	Image       string      `json:"ygg.grade.image,omitempty"`        // grade_started: the image the suite runs in
	ScorePath   string      `json:"ygg.grade.score_path,omitempty"`   // grade_finished: where score.json is, in the run folder
	Reward      *float64    `json:"ygg.grade.reward,omitempty"`       // grade_finished: a pointer, so a reward of 0 is still written
	FailToPass  string      `json:"ygg.grade.fail_to_pass,omitempty"` // grade_finished: "passed/total"
	PassToPass  string      `json:"ygg.grade.pass_to_pass,omitempty"`
	Reason      GradeReason `json:"ygg.grade.reason,omitempty"` // grade_refused: a GradeReason

	// routing_index_built; a count of 0 is left out
	IndexKind string `json:"ygg.routing.kind,omitempty"` // wiring or impact
	Edges     int    `json:"ygg.routing.edges,omitempty"`
	Extracted int    `json:"ygg.routing.extracted,omitempty"`
	Inferred  int    `json:"ygg.routing.inferred,omitempty"`
	// The bench the index was measured by (spec §8.3), when its pack sets one. Pointers, so a score of 0 is written.
	RoutingBench     *float64 `json:"ygg.routing.bench,omitempty"`     // the index's right-first score, 0 to 1
	RoutingBaseline  *float64 `json:"ygg.routing.baseline,omitempty"`  // the grep baseline's score on the same questions
	RoutingThreshold *float64 `json:"ygg.routing.threshold,omitempty"` // the bar the pack sets

	// pointer_contract_checked; Verdict is also deps_checked's and deps_bump's (pass or fail)
	Move     string `json:"ygg.pointer.move,omitempty"`
	Evidence string `json:"ygg.pointer.evidence,omitempty"` // extracted, inferred or oasdiff
	Verdict  string `json:"ygg.verdict,omitempty"`

	// deps_checked (Realm names the realm), deps_bump
	Findings int    `json:"ygg.deps.findings,omitempty"`
	Package  string `json:"ygg.deps.package,omitempty"`
	From     string `json:"ygg.deps.from,omitempty"`
	To       string `json:"ygg.deps.to,omitempty"`
	Stage    string `json:"ygg.deps.stage,omitempty"` // canary or rollout

	// run_started and run_resumed: the build of ygg that wrote the line (spec §10.2: a report records the factory version)
	FactoryVersion string `json:"ygg.factory.version,omitempty"`

	Prev string `json:"prev"` // hex SHA-256 of the previous line; 64 zeros on the first line
}

// WithUsage returns e with u's numbers in the usage fields.
func (e Event) WithUsage(u Usage) Event {
	e.InputTokens, e.OutputTokens, e.CacheReadTokens = u.InTok, u.OutTok, u.CacheTok
	e.Turns, e.Compactions, e.CostUSD, e.CostEstimated = u.Turns, u.Compactions, u.CostUSD, u.CostEstimated
	return e
}
