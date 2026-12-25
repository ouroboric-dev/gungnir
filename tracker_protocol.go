package gungnir

// TrackerProtocolVersion is the version of the tracker adapter protocol that every adapter speaks. describe is asked
// in this version alone.
const TrackerProtocolVersion = 1

// TrackerProtocolVersionSettings is version 1 with settings in the target of a request and the news about the
// adapter's copy of the tracker in an answer: NotSent, Stale and AsOf.
const TrackerProtocolVersionSettings = 2

// The one setting of an adapter that ygg reads too, and its value that says that the adapter starts containers, so
// ygg hands it the engine.
const (
	TrackerSettingRun   = "run"
	TrackerRunContainer = "container"
)

// TrackerTokenEnv is the environment variable the adapter reads its credential from.
const TrackerTokenEnv = "YGG_TRACKER_TOKEN" //nolint:gosec // a variable name, not a credential

// TrackerOp is an operation of the tracker adapter protocol.
type TrackerOp string

const (
	TrackerOpDescribe TrackerOp = "describe"
	TrackerOpGet      TrackerOp = "get"
	TrackerOpList     TrackerOp = "list"
	TrackerOpAdd      TrackerOp = "add"
	// TrackerOpUpdate changes what the request holds of the item (title, body, state, comment) and nothing else, and
	// answers only version and op. With expected, when the item is no longer in that state, the adapter changes
	// nothing and answers the error moved with state set to the state the item is in now. A comment sent twice with
	// the same id leaves one comment. A state the tracker does not have gets unknown_state; a state it has but will
	// not move the item to gets transition_refused.
	TrackerOpUpdate TrackerOp = "update"
	// TrackerOpDelete removes the one item of key and answers only version and op; after it, get of that key answers
	// not_found. An adapter whose tracker cannot delete, or whose credential may not, answers unsupported and
	// removes nothing.
	TrackerOpDelete TrackerOp = "delete"
)

// TrackerErrorKind says why a tracker adapter refused an operation.
type TrackerErrorKind string

const (
	TrackerErrorNotFound          TrackerErrorKind = "not_found"
	TrackerErrorCredentialRefused TrackerErrorKind = "credential_refused" //nolint:gosec // an error kind name, not a credential
	TrackerErrorRateLimited       TrackerErrorKind = "rate_limited"
	TrackerErrorUnreachable       TrackerErrorKind = "unreachable"
	TrackerErrorUnsupported       TrackerErrorKind = "unsupported"
	TrackerErrorMoved             TrackerErrorKind = "moved"
	TrackerErrorInvalid           TrackerErrorKind = "invalid"
	TrackerErrorUnknownState      TrackerErrorKind = "unknown_state"
	TrackerErrorTransitionRefused TrackerErrorKind = "transition_refused"
)

// AllTrackerErrorKinds returns a new slice of the nine error kinds in protocol order.
func AllTrackerErrorKinds() []TrackerErrorKind {
	return []TrackerErrorKind{
		TrackerErrorNotFound, TrackerErrorCredentialRefused, TrackerErrorRateLimited,
		TrackerErrorUnreachable, TrackerErrorUnsupported, TrackerErrorMoved, TrackerErrorInvalid,
		TrackerErrorUnknownState, TrackerErrorTransitionRefused,
	}
}

// TrackerError is the error an adapter answers with.
type TrackerError struct {
	Kind    TrackerErrorKind `json:"kind"`
	Message string           `json:"message"`
	State   string           `json:"state,omitempty"` // the state the item is in now; required for moved
	// States is for unknown_state: the states the tracker has, when the adapter can list them. transition_refused
	// has no field of its own: the tracker's reason is in Message.
	States []string `json:"states,omitempty"`
}

// Error returns the kind and the message.
func (e *TrackerError) Error() string {
	return string(e.Kind) + ": " + e.Message
}

// TrackerTarget says where in the tracker a request points, as the operator's config names it: the scope is the
// board, repository or path, the URL is the tracker's URL. A credential is never part of a request, and a setting is
// never one.
type TrackerTarget struct {
	Scope string `json:"scope,omitempty"`
	URL   string `json:"url,omitempty"`
	// Settings is the entry's settings as the operator wrote them, in version 2 and not in a describe. An adapter that
	// speaks version 2 refuses, with the error invalid, a setting it does not know and a value it does not take.
	Settings map[string]string `json:"settings,omitempty"`
}

// TrackerCan says what the tracker lets the adapter do. An adapter answers the error unsupported, and changes
// nothing, to an operation or a part of an update that it claims false: add when add is false, delete when delete is
// false, an update with comment when comment is false, with title or body when edit is false, with state when state
// is false. delete may also answer unsupported when delete is true, when the credential does not allow it.
type TrackerCan struct {
	Comment bool `json:"comment"` // an update may carry a comment
	Edit    bool `json:"edit"`    // an update may change the title and the body
	State   bool `json:"state"`   // an update may change the state
	Add     bool `json:"add"`
	Delete  bool `json:"delete"`
}

// TrackerRequest is a request to a tracker adapter; each operation names its own fields.
// Every operation may carry mapped_states: every state word of every stage of the project's stage map, each once.
// It only tells the adapter which words are states, so that the adapter can tell a state from another word of the
// tracker, such as a GitHub label. It never says which stage a word belongs to: ygg alone applies the map.
// An adapter ignores a request field that it does not know. A future request field that an adapter must not
// ignore needs a new protocol version; it is never added to version 1. A setting must not be ignored, so version 2 is
// what this rule asks for.
type TrackerRequest struct {
	Version   int       `json:"version"`
	Op        TrackerOp `json:"op"`
	Key       string    `json:"key,omitempty"`    // get, update, delete
	States    []string  `json:"states,omitempty"` // list
	ID        string    `json:"id,omitempty"`     // add (the request's id); update (the comment's id)
	Comment   string    `json:"comment,omitempty"`
	Title     string    `json:"title,omitempty"`    // add, update
	Body      *string   `json:"body,omitempty"`     // add, update; a pointer: an empty body is written as ""
	State     string    `json:"state,omitempty"`    // add, update
	Expected  string    `json:"expected,omitempty"` // update: the state the item must be in
	Labels    []string  `json:"labels,omitempty"`
	DependsOn []string  `json:"depends_on,omitempty"`
	Type      string    `json:"type,omitempty"`
	Parent    string    `json:"parent,omitempty"`

	MappedStates []string       `json:"mapped_states,omitempty"` // every operation, optional
	Target       *TrackerTarget `json:"target,omitempty"`        // every operation, optional
}

// TrackerAnswer is a tracker adapter's answer; each operation names its own fields. It has the version of its request,
// or version 1 when the adapter does not speak that version.
type TrackerAnswer struct {
	Version  int               `json:"version"`
	Op       TrackerOp         `json:"op"`
	Error    *TrackerError     `json:"error,omitempty"`
	Versions []int             `json:"versions,omitempty"` // describe
	Tracker  string            `json:"tracker,omitempty"`
	Fields   []string          `json:"fields,omitempty"`
	Can      *TrackerCan       `json:"can,omitempty"`
	Public   string            `json:"public,omitempty"`   // yes, no or unknown
	Item     *TrackerWireItem  `json:"item,omitempty"`     // get, add
	Items    []TrackerWireItem `json:"items,omitzero"`     // list: nil is left out, empty is written as []
	LeftOut  int               `json:"left_out,omitempty"` // list: the items the adapter holds and could not give

	// The news about the adapter's own copy of the tracker, in version 2 alone, each one line of text. An adapter with
	// no copy of its own leaves them out.
	NotSent string `json:"not_sent,omitempty"` // every answer: the copy holds a change that was not sent, and why
	Stale   string `json:"stale,omitempty"`    // get, list without an error: a wanted pull did not happen, and why
	AsOf    string `json:"as_of,omitempty"`    // get, list without an error: the last pull (RFC 3339, UTC), when none was made for this answer
}
