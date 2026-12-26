package schema

import (
	"sync"
	"testing"
)

// A schema is compiled once, whoever asks first, and all read the same one.
func TestASchemaIsCompiledOnce(t *testing.T) {
	const name = "hierarchy.schema.json"
	first, err := compileOnce(name)
	if err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			if s, err := compileOnce(name); err != nil || s != first {
				t.Errorf("another schema, or the error %v", err)
			}
			if err := validate("a file", name, "no object"); err == nil {
				t.Error("a wrong file passes")
			}
		})
	}
	all.Wait()
	if s, err := compileOnce("guardrails.schema.json"); err != nil || s == first {
		t.Errorf("another name gives the same schema, or the error %v", err)
	}
	for range 2 {
		if _, err := compileOnce("none.schema.json"); err == nil {
			t.Error("a schema that is not there compiles")
		}
	}
}
