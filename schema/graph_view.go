package schema

import (
	"encoding/json"
	"errors"
)

// GraphView is one pack as the graph editor shows it (ygg.graph-view/v1): the file's text, the nodes and refs
// read from it, and the verdict of the checks. It holds no pixel; a client lays the map out as it likes.
type GraphView struct {
	Pack    GraphViewPack   `json:"pack"`
	Text    string          `json:"text"` // the bytes of graph.yaml the view was built from
	Nodes   []GraphViewNode `json:"nodes"`
	Refs    []GraphViewRef  `json:"refs"`
	Verdict GraphVerdict    `json:"verdict"`
}

// GraphViewPack names the pack: the fields of pack.yaml, and the absolute folder.
type GraphViewPack struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Dir         string `json:"dir"`
	DesignInput bool   `json:"design_input"`
}

// KindReviewer is the kind of a loop's reviewer in a view; the other kinds are those of Gungnir (NodeKind).
const KindReviewer = "reviewer"

// GraphViewNode is one node of the graph. Line and EndLine are the 1-based lines of the view's text it spans.
type GraphViewNode struct {
	ID        string           `json:"id"`
	Kind      string           `json:"kind"` // a NodeKind, or KindReviewer
	Line      int              `json:"line"`
	EndLine   int              `json:"end_line"`
	Fields    []GraphViewField `json:"fields"`            // what the file gives, in the file's order
	Implied   []GraphViewField `json:"implied,omitempty"` // what Gungnir sets when the file does not
	Reviewers []GraphViewNode  `json:"reviewers,omitempty"`
	Body      []GraphViewNode  `json:"body,omitempty"`
}

// GraphViewField is one key of a node and its YAML value as JSON.
type GraphViewField struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// GraphViewRef is a reference from one node to another, by node id (a reviewer by its session key).
type GraphViewRef struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Kind    string `json:"kind"`
	Implied bool   `json:"implied,omitempty"` // true for the reruns Gungnir gave a gate
}

// GraphVerdict is what the checks say of the pack. Machine is absent when the contract part refused.
type GraphVerdict struct {
	Contract GraphVerdictPart  `json:"contract"`
	Machine  *GraphVerdictPart `json:"machine,omitempty"`
	Realm    string            `json:"realm,omitempty"` // the preview realm, or empty
}

// GraphVerdictPart is the result of one group of checks; Refusal is the text of the check that refused.
type GraphVerdictPart struct {
	OK      bool   `json:"ok"`
	Refusal string `json:"refusal,omitempty"`
}

// Check refuses a machine part after a contract that refused: the machine checks run only on a graph the
// contract accepts. The JSON Schema cannot say it.
func (v GraphVerdict) Check() error {
	if !v.Contract.OK && v.Machine != nil {
		return errors.New("the verdict has a machine part though the contract part refused")
	}
	return nil
}

// Check applies the rule of the verdict.
func (v GraphView) Check() error { return v.Verdict.Check() }

// GraphStore is what the operator can pick from (ygg.graph-store/v1), and the words that explain a graph.
type GraphStore struct {
	GraphsDir string            `json:"graphs_dir"`
	Packs     []GraphStorePack  `json:"packs"`
	Roles     []GraphStoreRole  `json:"roles"`
	Realms    []GraphStoreRealm `json:"realms"`
	About     GraphStoreAbout   `json:"about"` // the words of the graph contract; About() fills it
}

// GraphStoreAbout is the words of the graph contract, each a map from a name to its sentence: the node kinds (and
// KindReviewer), the keys of a node or a reviewer, the built-in sources and the contracts. The schema requires the
// four maps, so none is nil in a store that is written.
type GraphStoreAbout struct {
	Kinds     map[string]string `json:"kinds"`     // AboutKind
	Fields    map[string]string `json:"fields"`    // AboutField
	Sources   map[string]string `json:"sources"`   // AboutSource
	Contracts map[string]string `json:"contracts"` // AboutContract, by contract id
}

// GraphStorePack is a pack that loads (Version, Dir and Steps) or a folder that does not (Error).
type GraphStorePack struct {
	Name    string                `json:"name"`
	Version string                `json:"version,omitempty"`
	Dir     string                `json:"dir,omitempty"`
	Error   string                `json:"error,omitempty"`
	Steps   map[string]StepChoice `json:"steps,omitempty"` // by the step's name: what the pack's graph and factory.yaml choose for it
}

// GraphStoreRole is a role of factory.yaml. Reasoning, Images and Inactivity are what factory.yaml sets for the
// role, and each is left out of the JSON when unset; images: false reads as unset.
type GraphStoreRole struct {
	Name       string `json:"name"`
	Agent      string `json:"agent"`
	Model      string `json:"model"`
	Reasoning  string `json:"reasoning,omitempty"`
	Images     bool   `json:"images,omitempty"`
	Inactivity string `json:"inactivity,omitempty"`
	// Options is the role's options: block, as factory.yaml writes it; the adapter's own schema checks it.
	Options map[string]any `json:"options,omitempty"`
}

// GraphStoreRealm is a realm of factory.yaml and the check ladder of its recipe, in order.
type GraphStoreRealm struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Checks  []string `json:"checks"`
}
