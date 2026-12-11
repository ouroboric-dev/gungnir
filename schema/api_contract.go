package schema

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir"
	"go.yaml.in/yaml/v3"
)

// APIContract is the contract step's answer (ygg.contract/v1, change binding-contract-and-scenarios): the API's whole
// contract, one OpenAPI 3.1 document, as the text Odin publishes byte for byte as docs/contract/openapi.yaml. Check
// holds the rules the JSON Schema cannot say, so the step's check and submit refuse a contract while it drafts. With
// Blocked set, OpenAPI may be empty.
type APIContract struct {
	OpenAPI string           `json:"openapi,omitempty"`
	Blocked *gungnir.Blocked `json:"blocked,omitempty"`
	Notes   []string         `json:"notes,omitzero"`
}

// Operation is one operation of an API contract: its operationId, its method in upper case and its path.
type Operation struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

// HealthPath is the path of the API template's health route. Every contract keeps GET HealthPath (spec §9.3).
const HealthPath = "/api/healthz"

// Check refuses a contract whose document Operations refuses. A blocked answer is not read.
func (c APIContract) Check() error {
	if c.Blocked != nil {
		return nil
	}
	_, err := c.Operations()
	return err
}

// Operations reads the document and returns its operations in the document's order. It refuses, with a
// *ValidationError that lists every problem at a JSON pointer under /openapi: a text that does not parse as one
// OpenAPI 3.1 document, a path outside /api/, no GET /api/healthz, an operation with no operationId or with one that
// another operation has, and an error answer (4xx, 5xx) whose body has no reason code. A reason code is a required
// string property of the body, or of a required object property of it, whose values are listed with enum or const,
// as the template's health route gives its 503; a local $ref is followed. It reads the document as written: it
// resolves no file and takes no example as a schema.
func (c APIContract) Operations() ([]Operation, error) {
	r := &contractReader{}
	ops := r.read(c.OpenAPI)
	if len(r.problems) == 0 {
		return ops, nil
	}
	slices.Sort(r.problems)
	problems := slices.Compact(r.problems)
	return nil, &ValidationError{Contract: ContractAPI, Errors: problems[:min(len(problems), maxErrors)]}
}

// methods are the keys of a path item that are operations, in OpenAPI's order.
var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

var (
	openAPI31   = regexp.MustCompile(`^3\.1\.[0-9]+$`)
	errorStatus = regexp.MustCompile(`^[45]([0-9][0-9]|XX)$`)
)

// maxHops is the most $refs one reference is followed through before the reader gives up.
const maxHops = 16

// contractReader reads one document and keeps its problems.
type contractReader struct {
	root     *yaml.Node
	problems []string
}

func (r *contractReader) fail(at, format string, args ...any) {
	r.problems = append(r.problems, at+": "+fmt.Sprintf(format, args...))
}

func (r *contractReader) read(text string) []Operation {
	const at = "/openapi"
	dec := yaml.NewDecoder(strings.NewReader(text))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			r.fail(at, "the document is empty")
		} else {
			r.fail(at, "the document does not parse as YAML: %s", oneLine(err.Error()))
		}
		return nil
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		r.fail(at, "the text holds more than one YAML document")
		return nil
	}
	// Decoding into a value refuses what the tree allows: a key used twice in one mapping, and too many aliases.
	var plain any
	if err := doc.Decode(&plain); err != nil {
		r.fail(at, "the document does not parse as YAML: %s", oneLine(err.Error()))
		return nil
	}
	r.root = deref(&doc)
	if r.root == nil || r.root.Kind != yaml.MappingNode {
		r.fail(at, "the document is not a mapping of OpenAPI fields")
		return nil
	}
	switch v := get(r.root, "openapi"); {
	case v == nil:
		r.fail(at, "the document has no openapi; write openapi: 3.1.0")
	case v.Kind != yaml.ScalarNode || !openAPI31.MatchString(v.Value):
		r.fail(at+"/openapi", "the version is %s; the contract is OpenAPI 3.1 (3.1.x)", nodeText(v))
	}
	if info := get(r.root, "info"); info == nil {
		r.fail(at, "the document has no info")
	} else if info.Kind != yaml.MappingNode {
		r.fail(at+"/info", "is not a mapping")
	}
	paths := get(r.root, "paths")
	switch {
	case paths == nil:
		r.fail(at, "the document has no paths")
		return nil
	case paths.Kind != yaml.MappingNode:
		r.fail(at+"/paths", "is not a mapping of paths")
		return nil
	}
	var ops []Operation
	owner := map[string]Operation{}
	health := false
	for i := 0; i+1 < len(paths.Content); i += 2 {
		path, item := paths.Content[i].Value, deref(paths.Content[i+1])
		pat := at + "/paths/" + escPointer(path)
		if !strings.HasPrefix(path, "/api/") {
			r.fail(pat, "the path %s is outside /api/; every path of the contract starts with /api/", path)
		}
		if item == nil || item.Kind != yaml.MappingNode {
			r.fail(pat, "the path item is not a mapping")
			continue
		}
		for j := 0; j+1 < len(item.Content); j += 2 {
			key := item.Content[j].Value
			if !slices.Contains(methods, key) {
				continue
			}
			op, oat := deref(item.Content[j+1]), pat+"/"+key
			method := strings.ToUpper(key)
			if op == nil || op.Kind != yaml.MappingNode {
				r.fail(oat, "the operation %s %s is not a mapping", method, path)
				continue
			}
			if key == "get" && path == HealthPath {
				health = true
			}
			id := get(op, "operationId")
			switch {
			case id == nil || id.Kind != yaml.ScalarNode || strings.TrimSpace(id.Value) == "":
				r.fail(oat, "the operation %s %s has no operationId", method, path)
			case owner[id.Value].ID != "":
				first := owner[id.Value]
				r.fail(oat+"/operationId", "the operationId %s is used twice: by %s %s and by %s %s", id.Value, first.Method, first.Path, method, path)
			default:
				o := Operation{ID: id.Value, Method: method, Path: path}
				owner[id.Value] = o
				ops = append(ops, o)
			}
			r.errorAnswers(op, oat, method+" "+path)
		}
	}
	if !health {
		r.fail(at+"/paths", "the operation GET %s is missing; the contract keeps the API template's health route", HealthPath)
	}
	return ops
}

// errorAnswers checks that each error answer of the operation at oat has a reason code in its body.
func (r *contractReader) errorAnswers(op *yaml.Node, oat, name string) {
	responses := get(op, "responses")
	if responses == nil {
		return
	}
	if responses.Kind != yaml.MappingNode {
		r.fail(oat+"/responses", "is not a mapping of answers")
		return
	}
	for i := 0; i+1 < len(responses.Content); i += 2 {
		status := responses.Content[i].Value
		if !errorStatus.MatchString(status) {
			continue
		}
		if why := r.noReason(responses.Content[i+1]); why != "" {
			r.fail(oat+"/responses/"+escPointer(status), "the error answer %s of %s has no reason code: %s", status, name, why)
		}
	}
}

// noReason says why an error answer's body has no reason code, or "" when every body has one.
func (r *contractReader) noReason(answer *yaml.Node) string {
	answer, why := r.follow(answer)
	if why != "" {
		return why
	}
	content := get(answer, "content")
	if content == nil || content.Kind != yaml.MappingNode || len(content.Content) == 0 {
		return "it has no content"
	}
	for i := 0; i+1 < len(content.Content); i += 2 {
		media := content.Content[i].Value
		s := get(deref(content.Content[i+1]), "schema")
		if s == nil {
			return media + " has no schema"
		}
		s, why := r.follow(s)
		if why != "" {
			return why
		}
		if !r.hasReason(s, 0) {
			return "the schema of " + media + " has no required string property whose values are listed with enum or const"
		}
	}
	return ""
}

// hasReason tells whether the object schema s requires a reason code: a string property whose values are listed,
// directly, or in a required object property when depth is 0.
func (r *contractReader) hasReason(s *yaml.Node, depth int) bool {
	required, props := get(s, "required"), get(s, "properties")
	if required == nil || required.Kind != yaml.SequenceNode || props == nil {
		return false
	}
	for _, name := range required.Content {
		p, why := r.follow(get(props, name.Value))
		if p == nil || why != "" {
			continue
		}
		if isReasonCode(p) || depth == 0 && r.hasReason(p, 1) {
			return true
		}
	}
	return false
}

// isReasonCode tells whether the schema p is a string whose values are listed: a string const, or an enum of strings.
func isReasonCode(p *yaml.Node) bool {
	if t := get(p, "type"); t != nil && (t.Kind != yaml.ScalarNode || t.Value != "string") {
		return false
	}
	if c := get(p, "const"); c != nil {
		return isString(c)
	}
	e := get(p, "enum")
	return e != nil && e.Kind == yaml.SequenceNode && len(e.Content) > 0 && !slices.ContainsFunc(e.Content, func(v *yaml.Node) bool { return !isString(deref(v)) })
}

func isString(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str"
}

// follow returns the node n stands for, through its $refs, or why it cannot: a $ref outside this document, or to
// nothing in it.
func (r *contractReader) follow(n *yaml.Node) (*yaml.Node, string) {
	n = deref(n)
	for range maxHops {
		ref := get(n, "$ref")
		if ref == nil {
			return n, ""
		}
		target, ok := strings.CutPrefix(ref.Value, "#")
		if !ok || (target != "" && !strings.HasPrefix(target, "/")) {
			return nil, "the $ref " + ref.Value + " is not in this document"
		}
		if n = r.pointer(target); n == nil {
			return nil, "the $ref " + ref.Value + " is not in this document"
		}
	}
	return nil, "a $ref leads to itself"
}

// pointer returns the node at the JSON pointer p of the document, or nil.
func (r *contractReader) pointer(p string) *yaml.Node {
	n := r.root
	if p == "" {
		return n
	}
	for _, seg := range strings.Split(p[1:], "/") {
		seg = strings.NewReplacer("~1", "/", "~0", "~").Replace(seg)
		if n = get(n, seg); n == nil {
			return nil
		}
	}
	return n
}

// get returns the value of key in the mapping m, its aliases followed, or nil.
func get(m *yaml.Node, key string) *yaml.Node {
	m = deref(m)
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return deref(m.Content[i+1])
		}
	}
	return nil
}

// deref returns the node that n stands for: the content of a document, the target of an alias.
func deref(n *yaml.Node) *yaml.Node {
	for n != nil {
		switch {
		case n.Kind == yaml.AliasNode:
			n = n.Alias
		case n.Kind == yaml.DocumentNode && len(n.Content) == 1:
			n = n.Content[0]
		default:
			return n
		}
	}
	return nil
}

// nodeText is a scalar's value, or the kind of node it is not.
func nodeText(n *yaml.Node) string {
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	return "not a scalar"
}

func escPointer(s string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(s) }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
