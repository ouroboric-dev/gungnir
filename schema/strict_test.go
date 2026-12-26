package schema

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// strictRefusals are refused by every strict reader. Those with alias set use an anchor or an alias alone, which the
// lint config of pre-commit may hold. at is what the message holds: a line, or the reason where there is no line.
var strictRefusals = []struct {
	name, text, at string
	alias          bool
}{
	{name: "a second document", text: "a: 1\n---\nb: 1\n", at: "more than one"},
	{name: "an empty second document", text: "a: 1\n---\n", at: "more than one"},
	{name: "a second document that does not parse", text: "a: 1\n---\n[\n", at: "more than one"},
	{name: "a key twice", text: "a: 1\nb: 1\na: 2\n", at: "line 3"},
	{name: "a key twice, once in quotes", text: "a: 1\n\"a\": 2\n", at: "line 2"},
	{name: "a key twice, further down", text: "a:\n  - b: 1\n    b: 2\n", at: "line 3"},
	{name: "a number as a key", text: "1: a\n", at: "line 1"},
	{name: "a word that is no string as a key", text: "a: 1\ntrue: a\n", at: "line 2"},
	{name: "a day as a key", text: "2026-12-25: a\n", at: "line 1"},
	{name: "a list as a key", text: "? [a]\n: b\n", at: "line 1"},
	{name: "a tag of its own", text: "a: !foo 1\n", at: "line 1"},
	{name: "a tag of YAML", text: "a: !!str 1\n", at: "line 1"},
	{name: "a tag with no name", text: "a: ! 1\n", at: "line 1"},
	{name: "a tag with no name after a wide character", text: "{é: 1, a: ! 1}\n", at: "line 1"},
	{name: "a tag on a list", text: "a: ! [1]\n", at: "line 1"},
	{name: "a tag on a mapping", text: "a: !\n  b: 1\n", at: "line 1"},
	{name: "a tag on a key", text: "!!str a: 1\n", at: "line 1"},
	{name: "a tag on nothing", text: "a: !!null\n", at: "line 1"},
	{name: "an anchor", text: "a: &x 1\n", at: "line 1", alias: true},
	{name: "an anchor on a key", text: "&x a: 1\n", at: "line 1", alias: true},
	{name: "an alias", text: "a: &x 1\nb: *x\n", at: "line 1", alias: true},
	{name: "an alias with no anchor", text: "a: 1\nb: *x\n", at: "x"},
	{name: "a merge key", text: "a: &x {b: 1}\nc:\n  <<: *x\n", at: "line"},
	{name: "a merge key with no alias", text: "<<: {b: 1}\n", at: "line 1"},
	{name: "no number", text: "a: .nan\n", at: "line 1"},
	{name: "a number with no end", text: "a: [1, .inf]\n", at: "line 1"},
	{name: "a negative one", text: "a: -.INF\n", at: "line 1"},
	{name: "bytes that are not UTF-8", text: "a: \"\xff\"\n", at: "UTF-8"},
	{name: "UTF-16", text: "\xff\xfea\x00:\x00 \x001\x00", at: "UTF-8"},
	{name: "a byte order mark on a later line", text: "a:\n  b: 1\n\ufeff  c: 2\n", at: "a byte order mark inside the text"},
	{name: "two byte order marks", text: "\ufeff\ufeffa: 1\n", at: "a byte order mark inside the text"},
	{name: "a byte order mark in a comment", text: "a: 1 # \ufeff\n", at: "a byte order mark inside the text"},
	{name: "a byte order mark at the end", text: "a: 1\n\ufeff", at: "a byte order mark inside the text"},
	{name: "1 MiB and a byte", text: "a: 1\n#" + strings.Repeat("x", 1<<20-5), at: "1 MiB"},
	{name: "10,001 values", text: "[" + strings.Repeat("1,", 9999) + "1]", at: "10,000 values"}, // the list is a value too
	{name: "1 MiB of keys", text: manyKeys(1 << 20), at: "10,000 values"},
	{name: "1 MiB of keys in a second document", text: "a: 1\n---\n" + manyKeys(1<<20-10), at: "more than one"},
	{name: "text that does not parse", text: "a: [\n", at: "line"},
}

// manyKeys is a mapping of at most size bytes. The YAML library compares each key of a mapping with every other, so the
// limit on the values must stop the reading before that.
func manyKeys(size int) string {
	var b strings.Builder
	for i := 0; b.Len() < size-16; i++ {
		fmt.Fprintf(&b, "k%d: 1\n", i)
	}
	return b.String()
}

// decodes asks for the JSON form of what a reader returns.
func decodes(t *testing.T, read func(string, []byte) (any, error), text, want string) {
	t.Helper()
	got, err := read("f.yaml", []byte(text))
	if err != nil {
		t.Errorf("%.60q: %v", text, err)
		return
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != want {
		t.Errorf("%.60q = %.200s, want %s", text, raw, want)
	}
}

func refusesYAML(t *testing.T, read func(string, []byte) (any, error), text, at string) {
	t.Helper()
	got, err := read("f.yaml", []byte(text))
	if err == nil {
		t.Errorf("read as %.100v, want an error", got)
	} else if !strings.HasPrefix(err.Error(), "f.yaml: ") || !strings.Contains(err.Error(), at) {
		t.Errorf("error %q does not name the file and %q", err, at)
	}
}

func TestStrictYAML(t *testing.T) {
	for _, c := range strictRefusals {
		t.Run(c.name, func(t *testing.T) { refusesYAML(t, DecodeStrictYAML, c.text, c.at) })
	}
	decodes(t, DecodeStrictYAML, "a: 14\nb: \"14\"\nc: [true, ~, 1.5, \"! x\", \"<<\", \"*x\", 'a & b']\n\"<<\": {on: x}\n",
		`{"\u003c\u003c":{"on":"x"},"a":14,"b":"14","c":[true,null,1.5,"! x","\u003c\u003c","*x","a \u0026 b"]}`)
	decodes(t, DecodeStrictYAML, "%YAML 1.1\n---\na: 1\n...\n", `{"a":1}`)
	decodes(t, DecodeStrictYAML, "", `null`)
	decodes(t, DecodeStrictYAML, "\ufeffa: \"\\uFEFF\"\n", "{\"a\":\"\ufeff\"}")    // at the start, and written as its number
	decodes(t, DecodeStrictYAML, "a: 1\n#"+strings.Repeat("x", 1<<20-6), `{"a":1}`) // 1 MiB

	// factory.yaml and the other files are read as before.
	decodes(t, decodeYAML, "a: &x {b: !!str 1}\nc: *x\nd: {<<: *x}\n", `{"a":{"b":"1"},"c":{"b":"1"},"d":{"b":"1"}}`)
}

func TestLintConfigYAML(t *testing.T) {
	for _, c := range strictRefusals {
		if !c.alias {
			t.Run(c.name, func(t *testing.T) { refusesYAML(t, DecodeLintConfig, c.text, c.at) })
		}
	}
	decodes(t, DecodeLintConfig, "repos:\n  - repo: a\n    hooks: &h [{id: x, args: [--a]}]\n  - repo: b\n    hooks: *h\n",
		`{"repos":[{"hooks":[{"args":["--a"],"id":"x"}],"repo":"a"},{"hooks":[{"args":["--a"],"id":"x"}],"repo":"b"}]}`)
	decodes(t, DecodeLintConfig, "a: &k b\n*k : 1\n", `{"a":"b","b":1}`)
	decodes(t, DecodeLintConfig, "\ufeffa: 1\n", `{"a":1}`)

	list := func(n int) string { return "[" + strings.TrimSuffix(strings.Repeat("1,", n), ",") + "]" }
	grows := "a: &a " + list(10) + "\n"
	for c := 'b'; c <= 'z'; c++ { // each ten times the one before
		grows += fmt.Sprintf("%c: &%c [%s]\n", c, c, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*%c,", c-1), 10), ","))
	}
	for _, c := range []struct{ name, text, at string }{
		{"repos twice", "repos: []\nrepos: []\n", "line 2"},
		{"an alias in its own anchor", "&a [*a]\n", "line 1"},
		{"an alias in its own anchor, further down", "x: &a\n  b: [{c: *a}]\n", "line 2"},
		{"a merge key through an alias", "a: &k <<\n*k : {b: 1}\n", "line 2"},
		{"a key twice, once as an alias", "a: &k b\nb: 1\n*k : 2\n", "line 3"},
		{"an alias of a list as a key", "a: &k [b]\n*k : 2\n", "line 2"},
		{"a tag with no name after an anchor", "a: &k ! 1\n", "line 1"},
		{"a tag with no name, on the line after its anchor", "a: &k # why\n  ! 1\n", "line 1"},
		{"a tag with no name, after other line ends", "\ufeffa: \"x\u2028y\"\r\nb: ! 1\r\n", "line"},
		{"aliases that grow", grows, "10,000"},
		{"a long text many times", "a: &a " + strings.Repeat("x", 1<<19) + "\nb: [*a, *a]\n", "1 MiB"},
	} {
		t.Run(c.name, func(t *testing.T) { refusesYAML(t, DecodeLintConfig, c.text, c.at) })
	}
	for name, read := range map[string]func(string, []byte) (any, error){"strict": DecodeStrictYAML, "lint config": DecodeLintConfig} {
		got, err := read("f.yaml", []byte(list(9999)))
		if err != nil || reflect.ValueOf(got).Len() != 9999 {
			t.Errorf("%s: 10,000 values: err = %v", name, err)
		}
	}
}

// inTime asks that read ends in a time that is far above what it needs, and far below what a reader needs that copies
// the rest of a line for each value on it.
func inTime(t *testing.T, read func()) {
	t.Helper()
	start := time.Now()
	read()
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("took %v", took)
	}
}

func TestStrictYAMLOfOneLongLine(t *testing.T) {
	line := "[" + strings.Repeat("1,", 9900) + strings.Repeat("x", 1_000_000) + "]"
	inTime(t, func() {
		if _, err := DecodeStrictYAML("f.yaml", []byte(line)); err != nil {
			t.Error(err)
		}
	})
}

func TestLintConfigYAMLOfOneLongLine(t *testing.T) {
	long := strings.Repeat("x", 900_000)
	for name, text := range map[string]string{
		"values":  "[" + strings.Repeat("1,", 9900) + long + "]",
		"anchors": "[" + strings.Repeat("&a 1,", 9900) + long + "]",
		"aliases": "[&a #" + long + "\n 1," + strings.Repeat("*a,", 9900) + "]",
	} {
		t.Run(name, func(t *testing.T) {
			inTime(t, func() {
				if _, err := DecodeLintConfig("f.yaml", []byte(text)); err != nil {
					t.Error(err)
				}
			})
		})
	}
}
