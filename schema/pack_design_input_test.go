package schema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A graph pack declares that its runs need a design input, and a build realm declares that its leaf has a user
// interface (Yggdrasil v0 spec §4.1, §9.4).

func TestAGraphPackDeclaresThatItsRunsNeedADesignInput(t *testing.T) {
	dir := recipeRealm(t, "name: software\nversion: 0.1.0\ngraph: graph.yaml\ndesign_input: true\n")
	if err := os.WriteFile(filepath.Join(dir, "graph.yaml"), []byte("name: software\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := LoadPack(dir)
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if !p.DesignInput || p.HoldsRecipe() {
		t.Errorf("DesignInput = %v, HoldsRecipe() = %v; want a graph pack that needs a design input", p.DesignInput, p.HoldsRecipe())
	}
	if p, err := LoadPack(recipeRealm(t, recipe)); err != nil || p.DesignInput || p.Leaf.UI {
		t.Errorf("a pack that says nothing needs no design input and has no user interface: %+v, %v", p, err)
	}
}

func TestARealmDeclaresThatItsLeafHasAUserInterface(t *testing.T) {
	p, err := LoadPack(recipeRealm(t, strings.Replace(recipe, "  description: the api\n", "  description: the web\n  ui: true\n", 1)))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if !p.Leaf.UI {
		t.Error("Leaf.UI = false, want true")
	}
}

func TestLoadPackRefusesABadDesignDeclaration(t *testing.T) {
	cases := map[string]struct{ pack, want string }{
		"a design input with no graph": {"name: notes\nversion: 0.1.0\ndesign_input: true\n", "design_input belongs to a graph pack"},
		"a design input not a boolean": {"name: software\nversion: 0.1.0\ngraph: graph.yaml\ndesign_input: required\n", "design_input"},
		"ui not a boolean":             {strings.Replace(recipe, "  description: the api\n", "  description: the api\n  ui: web\n", 1), "ui"},
	}
	for name, c := range cases {
		if _, err := LoadPack(recipeRealm(t, c.pack)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error naming %q", name, err, c.want)
		}
	}
}
