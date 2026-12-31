// Package schema holds the JSON schemas of Yggdrasil's files, and parses the files against them.
// Every parser refuses what it can't read exactly; nothing missing or malformed is defaulted.
package schema

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

//go:embed *.schema.json
var files embed.FS

const base = "https://github.com/ouroboric-dev/gungnir/schema/"

// compile compiles one embedded schema. Its $id must be base + name. Every embedded schema is a
// resource of the compiler, so a schema may refer to another by its file name.
func compile(name string) (*jsonschema.Schema, error) {
	entries, err := files.ReadDir(".")
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	for _, e := range entries {
		raw, err := files.ReadFile(e.Name())
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if err := c.AddResource(base+e.Name(), doc); err != nil {
			return nil, err
		}
	}
	return c.Compile(base + name)
}

// schemas holds what compileOnce gave, by name. The names are those of this package, so there are few.
var schemas sync.Map

// compileOnce is compile, done once for each name: a check of a tree reads a thousand files against one schema. A compiled
// schema is only read, so all may use it at the same time.
func compileOnce(name string) (*jsonschema.Schema, error) {
	once, _ := schemas.LoadOrStore(name, sync.OnceValues(func() (*jsonschema.Schema, error) { return compile(name) }))
	return once.(func() (*jsonschema.Schema, error))()
}

// validate checks a decoded document against the named schema.
func validate(file, schemaName string, doc any) error {
	s, err := compileOnce(schemaName)
	if err != nil {
		return err
	}
	if err := s.Validate(doc); err != nil {
		return hidePasswords(fmt.Errorf("%s: %w", file, err))
	}
	return nil
}

// userInAddress finds what stands before the @ of an address, where a password may be. After a colon it goes past a /,
// which a password may hold. An @ in the path of an address with no colon before it stays.
var userInAddress = regexp.MustCompile(`://([^/\s]*:\S*|[^/\s]*)@`)

// hidePasswords takes the user and the password out of each address in an error's text, such as a key that is not known.
func hidePasswords(err error) error {
	if err == nil || !userInAddress.MatchString(err.Error()) {
		return err
	}
	return hiddenError{userInAddress.ReplaceAllString(err.Error(), "://…@"), err}
}

type hiddenError struct {
	text string
	err  error
}

func (e hiddenError) Error() string { return e.text }
func (e hiddenError) Unwrap() error { return e.err }

// quoted finds the text of the file that the decoder repeats, and which may be a credential: a value whose tag does not
// fit it, such as !!int before a word, and an alias with no anchor.
var quoted = []struct {
	text *regexp.Regexp
	with string
}{
	{regexp.MustCompile("(?s)cannot decode !!\\w+ `.*` as a "), "cannot decode a value as a "},
	{regexp.MustCompile("(?s)unknown anchor '.*' referenced"), "unknown anchor referenced"},
}

// keyTwice finds a key that stands twice. It is named when it has the form of a key of ours (plainKey); the line numbers
// stay in any case.
var keyTwice = regexp.MustCompile(`mapping key "(.*)" already defined`)

// decoderError is the decoder's refusal of file with no text in it that may be a credential.
func decoderError(file string, err error) error {
	text := err.Error()
	for _, q := range quoted {
		text = q.text.ReplaceAllString(text, q.with)
	}
	text = keyTwice.ReplaceAllStringFunc(text, func(s string) string {
		if plainKey.MatchString(keyTwice.FindStringSubmatch(s)[1]) {
			return s
		}
		return "mapping key already defined"
	})
	if text != err.Error() {
		return fmt.Errorf("%s: %s", file, text)
	}
	return fmt.Errorf("%s: %w", file, err)
}

// decodeYAML reads exactly one YAML document and returns it as JSON values, ready for validate.
// Duplicate keys are an error in the YAML decoder itself. A key that is not a string is refused
// before the value is decoded: what json.Marshal does with a map[interface{}]interface{} differs
// between Go versions, so a key the marshaler happens to stringify would be taken on one toolchain
// and refused on the other.
func decodeYAML(file string, data []byte) (any, error) {
	if err := refuseNonStringKeys(file, data); err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc any
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, decoderError(file, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: holds more than one YAML document", file)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		// .nan, .inf and -.inf are floats in YAML and have no JSON form; say where one is, not that a key is wrong.
		if path, ok := nonFinite(doc, ""); ok {
			return nil, fmt.Errorf("%s: %s must be a finite number", file, path)
		}
		return nil, fmt.Errorf("%s: every key must be a string: %w", file, err)
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(raw))
}

// refuseNonStringKeys decodes the document as a node and refuses a mapping key that is not a
// string, as a reader sees it. A merge key is not a key of the result, so it passes. An alias as a
// key stands for its anchor, which is checked instead.
func refuseNonStringKeys(file string, data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return decoderError(file, err)
	}
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: holds more than one YAML document", file)
	}
	for _, n := range doc.Content {
		if err := checkStringKeys(n); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	return nil
}

func checkStringKeys(n *yaml.Node) error {
	switch n.Kind {
	case yaml.SequenceNode:
		for _, e := range n.Content {
			if err := checkStringKeys(e); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind == yaml.AliasNode && k.Alias != nil {
				k = k.Alias
			}
			if k.Kind != yaml.ScalarNode || (k.ShortTag() != "!!str" && k.ShortTag() != "!!merge") {
				return fmt.Errorf("line %d: a key that is not a string", n.Content[i].Line)
			}
			if err := checkStringKeys(n.Content[i+1]); err != nil {
				return err
			}
		}
	}
	return nil
}

// nonFinite returns the dotted path of the first NaN or infinity in a decoded document, in key order.
func nonFinite(v any, path string) (string, bool) {
	switch v := v.(type) {
	case float64:
		return path, math.IsNaN(v) || math.IsInf(v, 0)
	case map[string]any:
		for _, k := range sortedKeys(v) {
			if p, ok := nonFinite(v[k], strings.TrimPrefix(path+"."+k, ".")); ok {
				return p, true
			}
		}
	case []any:
		for i, e := range v {
			if p, ok := nonFinite(e, fmt.Sprintf("%s[%d]", path, i)); ok {
				return p, true
			}
		}
	}
	return "", false
}

// decodeStrict decodes one YAML document into v and refuses unknown fields.
func decodeStrict(file string, data []byte, v any) error {
	if err := unmarshalKnown(data, v); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

// unmarshalKnown is yaml.Unmarshal that refuses unknown fields.
func unmarshalKnown(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// parseYAML validates data against the named schema, then decodes it into v.
func parseYAML(file, schemaName string, data []byte, v any) error {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return err
	}
	if err := validate(file, schemaName, doc); err != nil {
		return err
	}
	return decodeStrict(file, data, v)
}
