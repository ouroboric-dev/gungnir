package schema

import (
	"strings"
	"testing"
)

func TestFactoryRunName(t *testing.T) {
	f, err := ParseFactory("factory.yaml", []byte(factoryHead+"run_name:\n  reference:\n    pattern: '^(B-[0-9]+)'\n"), ad)
	if err != nil {
		t.Fatalf("ParseFactory() = %v", err)
	}
	if f.RunName == nil || f.RunName.Reference.Pattern != "^(B-[0-9]+)" {
		t.Errorf("RunName = %+v, want the pattern held", f.RunName)
	}
	if f, err := ParseFactory("factory.yaml", []byte(factoryHead), ad); err != nil || f.RunName != nil {
		t.Errorf("a config with no run_name = %+v, %v", f.RunName, err)
	}
	for name, pat := range map[string]string{
		"does not compile": `'('`,
		"zero groups":      `'^B-[0-9]+'`,
		"two groups":       `'^(B)-([0-9]+)'`,
		"empty":            `""`,
	} {
		_, err := ParseFactory("factory.yaml", []byte(factoryHead+"run_name:\n  reference:\n    pattern: "+pat+"\n"), ad)
		if err == nil || !strings.Contains(err.Error(), "run_name.reference.pattern") {
			t.Errorf("%s: ParseFactory() = %v, want an error naming run_name.reference.pattern", name, err)
		}
	}
	for name, y := range map[string]string{
		"a run_name key":   "run_name:\n  other: x\n  reference:\n    pattern: '^(B)'\n",
		"a reference key":  "run_name:\n  reference:\n    pattern: '^(B)'\n    other: x\n",
		"no reference key": "run_name:\n  other: x\n",
	} {
		_, err := ParseFactory("factory.yaml", []byte(factoryHead+y), ad)
		if err == nil {
			t.Errorf("%s: ParseFactory() = nil error", name)
		}
	}
}
