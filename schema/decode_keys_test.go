package schema

import "testing"

// decodeYAML must refuse a key that is not a string itself, the same on every Go version. Before it
// relied on json.Marshal of the decoded value: Go 1.26 refuses a map[interface{}]interface{} and so
// refused every such key, while Go 1.27 stringifies an integer key and decodes a !!binary key to a
// plain string, accepting what the other refuses. These cases fail on Go 1.27 and pass on Go 1.26
// only by accident of the marshaler.
func TestDecodeYAMLRefusesNonStringKeys(t *testing.T) {
	for _, c := range []struct{ name, text string }{
		{"an integer key", "1: x\n"},
		{"a boolean key", "true: x\n"},
		{"a float key", "1.5: x\n"},
		{"a binary key", "!!binary aGk=: x\n"},
		{"a null key", "null: x\n"},
		{"a day as a key", "2026-12-25: x\n"},
		{"an integer key further down", "a:\n  2: x\n"},
		{"a list as a key", "? [a, b]\n: x\n"},
		{"an alias to a number as a key", "a: &k 1\n*k : x\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if doc, err := decodeYAML("f.yaml", []byte(c.text)); err == nil {
				t.Errorf("decoded as %.100v, want an error", doc)
			}
		})
	}
}

// String keys stay readable: quoted, tagged and aliased ones, and the anchors, aliases and merge
// keys decodeYAML has always taken.
func TestDecodeYAMLTakesStringKeys(t *testing.T) {
	decodes(t, decodeYAML, "\"1\": x\n", `{"1":"x"}`)
	decodes(t, decodeYAML, "!!str 1: x\n", `{"1":"x"}`)
	decodes(t, decodeYAML, "a: &k b\n*k : 1\n", `{"a":"b","b":1}`)
	decodes(t, decodeYAML, "a: &x {b: !!str 1}\nc: *x\nd: {<<: *x}\n", `{"a":{"b":"1"},"c":{"b":"1"},"d":{"b":"1"}}`)
}
