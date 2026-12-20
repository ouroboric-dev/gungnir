package schema

import (
	"strings"
	"testing"
)

func TestParseLoopSettings(t *testing.T) {
	base := string(part(t, "loop.yaml"))
	cases := []struct {
		name  string
		extra string
		full  string
		first bool
		want  string // empty: parses; else a part of the refusal
	}{
		{"neither key", "", "", false, ""},
		{"full last", "full: last\n", FullLast, false, ""},
		{"full task", "full: task\n", FullTask, false, ""},
		{"full another value", "full: always\n", "", false, "full"},
		{"full not a string", "full: 1\n", "", false, "full"},
		{"checks_first true", "checks_first: true\n", "", true, ""},
		{"checks_first false", "checks_first: false\n", "", false, ""},
		{"checks_first a string", "checks_first: \"yes\"\n", "", false, "checks_first"},
		{"checks_first a number", "checks_first: 1\n", "", false, "checks_first"},
		{"a parameter sets full", "  f: { kind: switch, default: true, sets: full }\n", "", false, "full"},
		{"a parameter sets checks_first", "  c: { kind: switch, default: true, sets: checks_first }\n", "", false, "checks_first"},
	}
	for _, c := range cases {
		l, err := ParseLoop("loop.yaml", []byte(base+c.extra))
		if c.want != "" {
			if err == nil {
				t.Errorf("%s: want a refusal", c.name)
			} else if !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: error %q lacks %q", c.name, err, c.want)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if l.Full != c.full || l.ChecksFirst != c.first {
			t.Errorf("%s: Full %q, ChecksFirst %v", c.name, l.Full, l.ChecksFirst)
		}
	}
}
