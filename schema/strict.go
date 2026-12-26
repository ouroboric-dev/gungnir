package schema

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	maxStrictSize   = 1 << 20 // 1 MiB: of a file, and of the text of a lint config once its aliases are resolved
	maxStrictValues = 10_000  // of a file; an alias counts as all that it stands for
)

// DecodeStrictYAML reads one YAML document as decodeYAML does, and refuses what another reader could take differently
// (change layers-resolve-show-check, R7): a file that is not UTF-8, is larger than 1 MiB or holds a
// byte order mark after its start, a second document, a key twice, a key that is no string, a tag of any kind, an
// anchor, an alias, a merge key, a number that is not finite and more than 10,000 values.
func DecodeStrictYAML(file string, data []byte) (any, error) {
	return decodeChecked(file, data, false)
}

// DecodeLintConfig is DecodeStrictYAML for .pre-commit-config.yaml, whose format has aliases: it resolves them, as
// pre-commit does. It refuses an alias inside its own anchor, and a file that is too large once they are resolved.
func DecodeLintConfig(file string, data []byte) (any, error) {
	return decodeChecked(file, data, true)
}

func decodeChecked(file string, data []byte, aliases bool) (_ any, err error) {
	defer func() { err = hidePasswords(err) }()
	if len(data) > maxStrictSize {
		return nil, fmt.Errorf("%s: larger than 1 MiB", file)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%s: not UTF-8", file)
	}
	// Go's reader and the one of Python take a mark at the start of a line for spaces of another number, so that a key
	// belongs to one mapping here and to another there.
	if bytes.Contains(bytes.TrimPrefix(data, []byte("\ufeff")), []byte("\ufeff")) {
		return nil, fmt.Errorf("%s: a byte order mark inside the text", file)
	}
	// Decoding into a node compares no keys. decodeYAML compares each key of a mapping with every other, so nothing
	// may reach it that is not held to the limits: neither a large mapping nor a second document.
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: holds more than one YAML document", file)
	}
	w := strictWalk{lines: yamlLines(data), aliases: aliases, open: map[*yaml.Node]bool{}}
	for _, n := range doc.Content {
		if err := w.value(n); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	return decodeYAML(file, data)
}

// strictWalk walks a document as a reader sees it, with each alias resolved.
type strictWalk struct {
	lines        [][]rune
	aliases      bool                // anchors and aliases are allowed
	values, size int                 // what was seen so far
	open         map[*yaml.Node]bool // the lists and mappings around the current value
}

func refuseAt(n *yaml.Node, format string, args ...any) error {
	return fmt.Errorf("line %d: %s", n.Line, fmt.Sprintf(format, args...))
}

func (w *strictWalk) value(n *yaml.Node) error {
	if w.values++; w.values > maxStrictValues {
		return refuseAt(n, "more than 10,000 values")
	}
	at := n
	n, err := w.resolve(n)
	if err != nil {
		return err
	}
	if n.Kind == yaml.ScalarNode {
		var f float64
		if n.ShortTag() == "!!float" && (n.Decode(&f) != nil || math.IsNaN(f) || math.IsInf(f, 0)) {
			return refuseAt(at, "%s is not a finite number", n.Value)
		}
		return w.text(at, n)
	}
	if w.open[n] {
		return refuseAt(at, "an alias inside its own anchor")
	}
	w.open[n] = true
	defer delete(w.open, n)
	if n.Kind == yaml.SequenceNode {
		for _, e := range n.Content {
			if err := w.value(e); err != nil {
				return err
			}
		}
		return nil
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, err := w.resolve(n.Content[i])
		if err != nil {
			return err
		}
		switch {
		case k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge":
			return refuseAt(n.Content[i], "a merge key <<")
		case k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str":
			return refuseAt(n.Content[i], "a key that is not a string")
		case seen[k.Value]:
			return refuseAt(n.Content[i], "the key %q is there twice", k.Value)
		}
		seen[k.Value] = true
		if err := w.text(n.Content[i], k); err != nil {
			return err
		}
		if err := w.value(n.Content[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// resolve refuses a tag, and an anchor or an alias where none is allowed, and returns the node that n stands for.
func (w *strictWalk) resolve(n *yaml.Node) (*yaml.Node, error) {
	if !w.aliases && n.Kind == yaml.AliasNode {
		return nil, refuseAt(n, "an alias (*%s)", n.Value)
	}
	if !w.aliases && n.Anchor != "" {
		return nil, refuseAt(n, "an anchor (&%s)", n.Anchor)
	}
	if n.Kind == yaml.AliasNode {
		return n.Alias, nil // the walk has seen it, since an anchor stands before its aliases
	}
	if n.Style&yaml.TaggedStyle != 0 || w.bareTag(n) {
		return nil, refuseAt(n, "a tag")
	}
	return n, nil
}

// text counts the text of a scalar: many aliases of one long text are a small file and a large value.
func (w *strictWalk) text(at, n *yaml.Node) error {
	if w.size += len(n.Value); w.aliases && w.size > maxStrictSize {
		return refuseAt(at, "larger than 1 MiB, once the aliases are resolved")
	}
	return nil
}

// bareTag reports whether a node has the tag "!", which the decoder drops without a word. A node starts at its anchor
// or its tag, and nothing else that starts a node starts with a !. It copies no text: one line may hold every value.
func (w *strictWalk) bareTag(n *yaml.Node) bool {
	if n.Line < 1 || n.Line > len(w.lines) || n.Column < 1 || n.Column > len(w.lines[n.Line-1])+1 {
		return false
	}
	at := w.lines[n.Line-1][n.Column-1:]
	if n.Anchor == "" {
		return len(at) > 0 && at[0] == '!'
	}
	at = at[min(len(at), 1+utf8.RuneCountInString(n.Anchor)):]
	for line := n.Line; ; line++ { // the tag may stand after a comment, on a later line
		for len(at) > 0 && (at[0] == ' ' || at[0] == '\t') {
			at = at[1:]
		}
		if len(at) > 0 && at[0] != '#' || line == len(w.lines) {
			return len(at) > 0 && at[0] == '!'
		}
		at = w.lines[line]
	}
}

// yamlLines splits a document into the lines that the decoder counts, with no byte order mark.
func yamlLines(data []byte) [][]rune {
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(text)
	var lines [][]rune
	for _, l := range strings.Split(text, "\n") {
		lines = append(lines, []rune(l))
	}
	return lines
}
