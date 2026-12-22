package gungnir

// TrackerProtocolVersion is the version of the tracker adapter protocol.
const TrackerProtocolVersion = 1

// TrackerTokenEnv is the environment variable the adapter reads its credential from.
const TrackerTokenEnv = "YGG_TRACKER_TOKEN" //nolint:gosec // a variable name, not a credential

// TrackerOp is an operation of the tracker adapter protocol.
type TrackerOp string

const (
	TrackerOpDescribe TrackerOp = "describe"
	TrackerOpGet      TrackerOp = "get"
	TrackerOpList     TrackerOp = "list"
	TrackerOpReport   TrackerOp = "report"
	TrackerOpCreate   TrackerOp = "create"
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
)

// AllTrackerErrorKinds returns a new slice of the seven error kinds in protocol order.
func AllTrackerErrorKinds() []TrackerErrorKind {
	return []TrackerErrorKind{
		TrackerErrorNotFound, TrackerErrorCredentialRefused, TrackerErrorRateLimited,
		TrackerErrorUnreachable, TrackerErrorUnsupported, TrackerErrorMoved, TrackerErrorInvalid,
	}
}

// TrackerError is the error an adapter answers with.
type TrackerError struct {
	Kind    TrackerErrorKind `json:"kind"`
	Message string           `json:"message"`
	State   string           `json:"state,omitempty"` // the state the item is in now; required for moved
}

// Error returns the kind and the message.
func (e *TrackerError) Error() string {
	return string(e.Kind) + ": " + e.Message
}

// TrackerMove asks a report to move an item to a state, if it is in the expected one.
type TrackerMove struct {
	To       string `json:"to"`
	Expected string `json:"expected"`
}

// TrackerTarget says where in the tracker a request points, as the operator's config names it: the scope is the
// board, repository or path, the URL is the tracker's URL. A credential is never part of a request.
type TrackerTarget struct {
	Scope string `json:"scope,omitempty"`
	URL   string `json:"url,omitempty"`
}

// TrackerCan says what the tracker lets the adapter do.
type TrackerCan struct {
	Comment bool `json:"comment"`
	Move    bool `json:"move"`
	Create  bool `json:"create"`
}

// TrackerRequest is a request to a tracker adapter; each operation names its own fields.
type TrackerRequest struct {
	Version   int          `json:"version"`
	Op        TrackerOp    `json:"op"`
	Key       string       `json:"key,omitempty"`    // get, report
	States    []string     `json:"states,omitempty"` // list
	ID        string       `json:"id,omitempty"`     // report, create
	Comment   string       `json:"comment,omitempty"`
	Move      *TrackerMove `json:"move,omitempty"`
	Title     string       `json:"title,omitempty"` // create
	Body      *string      `json:"body,omitempty"`  // a pointer: create writes an empty body as ""
	State     string       `json:"state,omitempty"`
	Labels    []string     `json:"labels,omitempty"`
	DependsOn []string     `json:"depends_on,omitempty"`
	Type      string       `json:"type,omitempty"`
	Parent    string       `json:"parent,omitempty"`

	Target *TrackerTarget `json:"target,omitempty"` // every operation, optional
}

// TrackerAnswer is a tracker adapter's answer; each operation names its own fields.
type TrackerAnswer struct {
	Version  int               `json:"version"`
	Op       TrackerOp         `json:"op"`
	Error    *TrackerError     `json:"error,omitempty"`
	Versions []int             `json:"versions,omitempty"` // describe
	Tracker  string            `json:"tracker,omitempty"`
	Fields   []string          `json:"fields,omitempty"`
	Can      *TrackerCan       `json:"can,omitempty"`
	Public   string            `json:"public,omitempty"` // yes, no or unknown
	Item     *TrackerWireItem  `json:"item,omitempty"`   // get, create
	Items    []TrackerWireItem `json:"items,omitzero"`   // list: nil is left out, empty is written as []
}
