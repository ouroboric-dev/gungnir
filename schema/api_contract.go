package schema

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ouroboric-dev/gungnir"
	"go.yaml.in/yaml/v3"
)

// APIContract is the contract step's answer (ygg.contract/v1, change binding-contract-and-scenarios): the API's whole
// contract, one OpenAPI 3.1 document, as the text Odin publishes byte for byte as docs/contract/openapi.yaml. Check
// holds the rules the JSON Schema cannot say, so the step's check and submit refuse a contract while it drafts. With
// Blocked set, OpenAPI may be empty.
//
// It is not the built-in source api_contract (SourceAPIContract): that source is the contract file of the leaf that a
// task's leaf consumes, at the commit the project records, which the API leaf's own tasks grow. An APIContract is
// written whole before any task, and binds every leaf of a run of a graph that holds a contract step.
type APIContract struct {
	OpenAPI string           `json:"openapi,omitempty"`
	Blocked *gungnir.Blocked `json:"blocked,omitempty"`
	Notes   []string         `json:"notes,omitzero"`
}

// APIOperation is one operation of an API contract: its operationId, its method in upper case and its path. The
// plan check reads the ids (CS-T02); Odin finds the health route by method and path (CS-T04).
type APIOperation struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

// MaxAPIContractBytes is the most bytes of an API contract's text. The schema's maxLength counts characters.
const MaxAPIContractBytes = 1 << 20

// MaxOperationID is the most characters of an operationId: the most a plan task's operations entry holds
// (plan.schema.json), so every operation of a contract can be listed by the task that builds it.
const MaxOperationID = 200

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

// Operations reads the document and returns its operations in the document's order. It refuses, with a *ValidationError
// that lists every problem at a JSON pointer under /openapi: a text over MaxAPIContractBytes or that does not parse as
// one OpenAPI 3.1 document, a YAML merge key (<<) anywhere, refused before any other rule, a path outside /api/, a path
// item given as a $ref, no GET /api/healthz, an operation with no operationId, with spaces around it, over
// MaxOperationID characters, other than an ASCII letter then ASCII letters and digits, with one that another operation
// has, or with one that differs from another's only in the case of its first letter, an operation with no responses, an
// answer key for a range in lower case (4xx for 4XX), and an error answer (4XX, 5XX, or a default with content) whose
// body has no reason code. These rules follow what the realms' checks read: the Go realm's authorisation rung
// (helheim-go devcontainer/checks/lib/authz) and the web realm's contract probe (midgard-react
// devcontainer/checks/lib/probe.mjs), so a contract that binds every task passes them. A path item given by a YAML
// alias is read, as they read it. A reason code is a required string property of the body, or of a required object
// property of it, whose values are listed with enum or const, as the template's health route gives its 503. A local
// $ref is followed, of an answer or a schema, and the members of an allOf are merged; a oneOf or an anyOf is not read.
// It resolves no file and takes no example as a schema.
func (c APIContract) Operations() ([]APIOperation, error) {
	r := &contractReader{}
	ops := r.read(c.OpenAPI)
	if len(r.problems) == 0 {
		return ops, nil
	}
	slices.Sort(r.problems)
	problems := slices.Compact(r.problems)
	return nil, &ValidationError{Contract: ContractAPI, Errors: problems[:min(len(problems), maxErrors)]}
}

// openAPIMethods are the keys of a path item that are operations, in OpenAPI's order.
var openAPIMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

var (
	openAPIVersion31   = regexp.MustCompile(`^3\.1\.[0-9]+$`)
	openAPIErrorStatus = regexp.MustCompile(`^[45]([0-9][0-9]|XX)$`)
	// openAPIRange is an answer key for a range of statuses, in any case. The web realm's contract probe reads only
	// 1XX to 5XX (midgard-react devcontainer/checks/lib/probe.mjs, declared), so a range in lower case is refused.
	openAPIRange = regexp.MustCompile(`^[1-5][xX][xX]$`)
	// operationIDPattern is the operationId the Go realm's authorisation rung takes (helheim-go
	// devcontainer/checks/lib/authz): an ASCII letter, then ASCII letters and digits.
	operationIDPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
)

// maxRefHops is the most $refs one reference is followed through, and the deepest allOf that is merged.
const maxRefHops = 16

// contractReader reads one document and keeps its problems.
type contractReader struct {
	root     *yaml.Node
	problems []string
}

func (r *contractReader) fail(at, format string, args ...any) {
	r.problems = append(r.problems, at+": "+fmt.Sprintf(format, args...))
}

func (r *contractReader) read(text string) []APIOperation {
	const at = "/openapi"
	if len(text) > MaxAPIContractBytes {
		r.fail(at, "the text is %d bytes; the most is %d", len(text), MaxAPIContractBytes)
		return nil
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			r.fail(at, "the document is empty")
		} else {
			r.fail(at, "the document does not parse as YAML: %s", contractOneLine(err.Error()))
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
		r.fail(at, "the document does not parse as YAML: %s", contractOneLine(err.Error()))
		return nil
	}
	// A merge key is refused before any rule reads the document: a rule would read the mapping without what the merge
	// brings in, and the realms' checks may read it otherwise.
	if r.mergeKeys(yamlDeref(&doc), at, nil); len(r.problems) > 0 {
		return nil
	}
	r.root = yamlDeref(&doc)
	if r.root == nil || r.root.Kind != yaml.MappingNode {
		r.fail(at, "the document is not a mapping of OpenAPI fields")
		return nil
	}
	switch v := yamlGet(r.root, "openapi"); {
	case v == nil:
		r.fail(at, "the document has no openapi; write openapi: 3.1.0")
	case v.Kind != yaml.ScalarNode || !openAPIVersion31.MatchString(v.Value):
		r.fail(at+"/openapi", "the version is %s; the contract is OpenAPI 3.1 (3.1.x)", yamlText(v))
	}
	if info := yamlGet(r.root, "info"); info == nil {
		r.fail(at, "the document has no info")
	} else if info.Kind != yaml.MappingNode {
		r.fail(at+"/info", "is not a mapping")
	}
	paths := yamlGet(r.root, "paths")
	switch {
	case paths == nil:
		r.fail(at, "the document has no paths")
		return nil
	case paths.Kind != yaml.MappingNode:
		r.fail(at+"/paths", "is not a mapping of paths")
		return nil
	}
	var ops []APIOperation
	owner := map[string]APIOperation{}
	// byTestName holds each id by the name the Go realm gives its test, TestCrossTenant and the id with its first
	// letter in upper case: two ids apart only by that letter's case would name one test.
	byTestName := map[string]APIOperation{}
	health := false
	for i := 0; i+1 < len(paths.Content); i += 2 {
		path := paths.Content[i].Value
		pat := at + "/paths/" + escPointer(path)
		if !strings.HasPrefix(path, "/api/") {
			r.fail(pat, "the path %s is outside /api/; every path of the contract starts with /api/", path)
		}
		item := yamlDeref(paths.Content[i+1])
		if ref := yamlGet(item, "$ref"); ref != nil {
			r.fail(pat, "the path item of %s is a $ref to %s; write the path item in place, so that the realm's checks can read its routes", path, yamlText(ref))
			continue
		}
		if item == nil || item.Kind != yaml.MappingNode {
			r.fail(pat, "the path item is not a mapping")
			continue
		}
		for j := 0; j+1 < len(item.Content); j += 2 {
			key := item.Content[j].Value
			if !slices.Contains(openAPIMethods, key) {
				continue
			}
			op, oat := yamlDeref(item.Content[j+1]), pat+"/"+key
			method := strings.ToUpper(key)
			if op == nil || op.Kind != yaml.MappingNode {
				r.fail(oat, "the operation %s %s is not a mapping", method, path)
				continue
			}
			if key == "get" && path == HealthPath {
				health = true
			}
			id := yamlGet(op, "operationId")
			switch {
			case id == nil || id.Kind != yaml.ScalarNode || strings.TrimSpace(id.Value) == "":
				r.fail(oat, "the operation %s %s has no operationId", method, path)
			case strings.TrimSpace(id.Value) != id.Value:
				r.fail(oat+"/operationId", "the operationId %q has spaces around it", id.Value)
			case utf8.RuneCountInString(id.Value) > MaxOperationID:
				r.fail(oat+"/operationId", "the operationId is %d characters; the most is %d, as a plan task lists it", utf8.RuneCountInString(id.Value), MaxOperationID)
			case !operationIDPattern.MatchString(id.Value):
				r.fail(oat+"/operationId", "the operationId %s is not a letter then letters and digits; write it in camelCase, such as listGalleries", id.Value)
			case owner[id.Value].ID != "":
				first := owner[id.Value]
				r.fail(oat+"/operationId", "the operationId %s is used twice: by %s %s and by %s %s", id.Value, first.Method, first.Path, method, path)
			case byTestName[testName(id.Value)].ID != "":
				first := byTestName[testName(id.Value)]
				r.fail(oat+"/operationId", "the operationId %s differs from %s (%s %s) only in the case of its first letter; the realm names one test after both (TestCrossTenant%s), so rename one",
					id.Value, first.ID, first.Method, first.Path, testName(id.Value))
			default:
				o := APIOperation{ID: id.Value, Method: method, Path: path}
				owner[id.Value] = o
				byTestName[testName(o.ID)] = o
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

// testName is an operationId with its first letter in upper case, as the Go realm's authorisation rung names its
// test. The id is ASCII.
func testName(id string) string { return strings.ToUpper(id[:1]) + id[1:] }

// mergeKeys refuses each mapping under n, n included, that holds a YAML merge key (<<): at, the JSON pointer of n,
// and segs, its unescaped segments under the document, name the place. An alias is not followed: its anchor is read
// where it is written.
func (r *contractReader) mergeKeys(n *yaml.Node, at string, segs []string) {
	switch {
	case n == nil:
	case n.Kind == yaml.SequenceNode:
		for i, v := range n.Content {
			r.mergeKeys(v, fmt.Sprintf("%s/%d", at, i), append(slices.Clip(segs), fmt.Sprint(i)))
		}
	case n.Kind == yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i] // keys are not walked: yaml.v3 refuses a mapping as a key ("invalid map key") before this
			if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
				what := "the mapping"
				switch {
				case len(segs) == 2 && segs[0] == "paths":
					what = "the path item of " + segs[1]
				case len(segs) == 3 && segs[0] == "paths" && slices.Contains(openAPIMethods, segs[2]):
					what = "the operation " + strings.ToUpper(segs[2]) + " " + segs[1]
				}
				r.fail(at, "%s holds a YAML merge key (<<); write it in place, so that the realm's checks read what it holds", what)
				continue
			}
			r.mergeKeys(n.Content[i+1], at+"/"+escPointer(k.Value), append(slices.Clip(segs), k.Value))
		}
	}
}

// errorAnswers checks the answers of the operation at oat: there is at least one, a range is written in upper case,
// and each error answer has a reason code in its body: a 4XX or 5XX answer, and a default answer that has content or
// cannot be read.
func (r *contractReader) errorAnswers(op *yaml.Node, oat, name string) {
	responses := yamlGet(op, "responses")
	switch {
	case responses == nil:
		r.fail(oat, "the operation %s has no responses; declare each answer it gives, as the realm's checks read them", name)
		return
	case responses.Kind != yaml.MappingNode:
		r.fail(oat+"/responses", "is not a mapping of answers")
		return
	case len(responses.Content) == 0:
		r.fail(oat+"/responses", "the operation %s has no responses; declare each answer it gives, as the realm's checks read them", name)
		return
	}
	for i := 0; i+1 < len(responses.Content); i += 2 {
		status := responses.Content[i].Value
		if openAPIRange.MatchString(status) && status != strings.ToUpper(status) {
			r.fail(oat+"/responses/"+escPointer(status), "the answer %s of %s is a range in lower case; write %s, as the realm's checks read it", status, name, strings.ToUpper(status))
			continue
		}
		answer, why := r.follow(responses.Content[i+1])
		switch {
		case openAPIErrorStatus.MatchString(status):
		case status == "default" && (why != "" || yamlGet(answer, "content") != nil):
		default:
			continue
		}
		if why == "" {
			why = r.noReason(answer)
		}
		if why != "" {
			r.fail(oat+"/responses/"+escPointer(status), "the error answer %s of %s has no reason code: %s", status, name, why)
		}
	}
}

// noReason says why an error answer's body has no reason code, or "" when every body has one.
func (r *contractReader) noReason(answer *yaml.Node) string {
	content := yamlGet(answer, "content")
	if content == nil || content.Kind != yaml.MappingNode || len(content.Content) == 0 {
		return "it has no content"
	}
	for i := 0; i+1 < len(content.Content); i += 2 {
		media := content.Content[i].Value
		s := yamlGet(content.Content[i+1], "schema")
		if s == nil {
			return media + " has no schema"
		}
		s, why := r.follow(s)
		if why != "" {
			return why
		}
		choices := false
		if !r.hasReason(s, 0, &choices) {
			why := "the schema of " + media + " has no required string property whose values are listed with enum or const"
			if choices {
				why += "; put the reason code in properties and required, not inside oneOf or anyOf"
			}
			return why
		}
	}
	return ""
}

// hasReason tells whether the object schema s requires a reason code: a string property whose values are listed,
// directly, or in a required object property when depth is 0. It sets choices when it passes over a oneOf or anyOf.
func (r *contractReader) hasReason(s *yaml.Node, depth int, choices *bool) bool {
	sh := objectShape{merged: map[*yaml.Node]bool{}}
	r.merge(s, &sh, 0)
	*choices = *choices || sh.choices
	for _, name := range sh.required {
		for _, def := range sh.definitions(name) {
			p, why := r.follow(def)
			if p == nil || why != "" {
				continue
			}
			if isReasonCode(p) || depth == 0 && r.hasReason(p, 1, choices) {
				return true
			}
		}
	}
	return false
}

// objectShape is what an object schema requires and the mappings of its properties, with its allOf merged in.
type objectShape struct {
	required []string
	props    []*yaml.Node
	choices  bool                // a oneOf or an anyOf is there, which is not merged
	merged   map[*yaml.Node]bool // the schemas merged so far: each is merged once, however many paths lead to it
}

// definitions lists every definition of the property name: under allOf, each of them applies.
func (sh *objectShape) definitions(name string) []*yaml.Node {
	var defs []*yaml.Node
	for _, p := range sh.props {
		if v := yamlGet(p, name); v != nil {
			defs = append(defs, v)
		}
	}
	return defs
}

// merge adds the schema s to the shape: its required names, its properties, and each member of its allOf, through
// its $ref. A schema already merged is skipped, so a cycle or a member listed many times costs one visit.
func (r *contractReader) merge(s *yaml.Node, sh *objectShape, depth int) {
	if s == nil || depth > maxRefHops || sh.merged[s] {
		return
	}
	sh.merged[s] = true
	if req := yamlGet(s, "required"); req != nil && req.Kind == yaml.SequenceNode {
		for _, n := range req.Content {
			sh.required = append(sh.required, yamlDeref(n).Value)
		}
	}
	if p := yamlGet(s, "properties"); p != nil && p.Kind == yaml.MappingNode {
		sh.props = append(sh.props, p)
	}
	if yamlGet(s, "oneOf") != nil || yamlGet(s, "anyOf") != nil {
		sh.choices = true
	}
	if all := yamlGet(s, "allOf"); all != nil && all.Kind == yaml.SequenceNode {
		for _, m := range all.Content {
			if member, why := r.follow(m); why == "" {
				r.merge(member, sh, depth+1)
			}
		}
	}
}

// isReasonCode tells whether the schema p is a string whose values are listed: a string const, or an enum of strings.
// Its type, if it says one, is string or a list that holds string.
func isReasonCode(p *yaml.Node) bool {
	switch t := yamlGet(p, "type"); {
	case t == nil:
	case t.Kind == yaml.ScalarNode && t.Value == "string":
	case t.Kind == yaml.SequenceNode && slices.ContainsFunc(t.Content, func(v *yaml.Node) bool { return yamlDeref(v).Value == "string" }):
	default:
		return false
	}
	if c := yamlGet(p, "const"); c != nil {
		return yamlIsString(c)
	}
	e := yamlGet(p, "enum")
	return e != nil && e.Kind == yaml.SequenceNode && len(e.Content) > 0 &&
		!slices.ContainsFunc(e.Content, func(v *yaml.Node) bool { return !yamlIsString(yamlDeref(v)) })
}

func yamlIsString(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str"
}

// follow returns the node n stands for, through its $refs, or why it cannot: a $ref outside this document, to
// nothing in it, or in a circle.
func (r *contractReader) follow(n *yaml.Node) (*yaml.Node, string) {
	n = yamlDeref(n)
	first := ""
	for range maxRefHops {
		ref := yamlGet(n, "$ref")
		if ref == nil {
			return n, ""
		}
		if first == "" {
			first = ref.Value
		}
		target, ok := strings.CutPrefix(ref.Value, "#")
		if !ok || (target != "" && !strings.HasPrefix(target, "/")) {
			return nil, "the $ref " + ref.Value + " is not in this document"
		}
		if n = r.pointer(target); n == nil {
			return nil, "the $ref " + ref.Value + " is not in this document"
		}
	}
	return nil, "the $ref " + first + " goes round in a circle"
}

// pointer returns the node at the JSON pointer p of the document, or nil.
func (r *contractReader) pointer(p string) *yaml.Node {
	n := r.root
	if p == "" {
		return n
	}
	for _, seg := range strings.Split(p[1:], "/") {
		seg = strings.NewReplacer("~1", "/", "~0", "~").Replace(seg)
		if n = yamlGet(n, seg); n == nil {
			return nil
		}
	}
	return n
}

// yamlGet returns the value of key in the mapping m, its aliases followed, or nil.
func yamlGet(m *yaml.Node, key string) *yaml.Node {
	m = yamlDeref(m)
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return yamlDeref(m.Content[i+1])
		}
	}
	return nil
}

// yamlDeref returns the node that n stands for: the content of a document, the target of an alias.
func yamlDeref(n *yaml.Node) *yaml.Node {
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

// yamlText is a scalar's value, or says that the node is not one.
func yamlText(n *yaml.Node) string {
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	return "not a scalar"
}

func escPointer(s string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(s) }

func contractOneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
