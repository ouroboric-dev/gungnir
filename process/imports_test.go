package process

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestProcessImportsNothingButGungnirAndYAML keeps the package to Gungnir, the standard library and yaml.v3 (spec
// §2): Odin and the graph editor import it, and it reads libraries only through fs.FS.
func TestProcessImportsNothingButGungnirAndYAML(t *testing.T) {
	allowed := map[string]bool{
		"github.com/ouroboric-dev/gungnir":        true,
		"github.com/ouroboric-dev/gungnir/schema": true,
		"go.yaml.in/yaml/v3":                      true,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, src, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		read++
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			first, _, _ := strings.Cut(path, "/")
			if !allowed[path] && strings.Contains(first, ".") {
				t.Errorf("%s imports %s: the package imports only gungnir, the standard library and go.yaml.in/yaml/v3", f, path)
			}
		}
	}
	if read == 0 {
		t.Fatal("no file of the package was read")
	}
}
