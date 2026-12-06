package schema

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

// recipesDoc is the answer of the recipes session: one recipe for each component of the outline.
const recipesDoc = `{"components": [
  {"name": "photo-grid", "purpose": "The photos of a gallery.", "parts": [
    {"part": "root", "state": "base", "tokens": [{"property": "gap", "tokens": ["--space-2"]}],
     "layout": [{"property": "display", "value": "grid"}]},
    {"part": "tile", "state": "hover", "tokens": [{"property": "box-shadow", "tokens": ["--shadow-card"]}], "layout": []}
  ]}
], "notes": ["photo-grid keeps its recipe."]}`

func TestARecipesAnswerIsRead(t *testing.T) {
	r, err := Decode[UIRecipes](ContractUIRecipes, []byte(recipesDoc))
	if err != nil || len(r.Components) != 1 || r.Components[0].Parts[1].Tokens[0].Tokens[0] != "--shadow-card" {
		t.Fatalf("Decode(recipes) = %+v, %v", r, err)
	}
	if _, err := Decode[UIRecipes](ContractUIRecipes, []byte(`{"blocked": {"reason": "The design input has no tokens."}}`)); err != nil {
		t.Errorf("blocked recipes are refused: %v", err)
	}
	if _, err := Decode[UIRecipes](ContractUIRecipes, []byte(`{"components": []}`)); err != nil {
		t.Errorf("no recipe at all is refused (an outline with no product component): %v", err)
	}
}

// The recipes check is the check of ygg.ui/v1: the same document refused for the same reason, with the same pointer.
func TestTheRecipesCheckIsTheOneUIUses(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"a literal":              {`"tokens": ["--shadow-card"]`, `"tokens": ["0 0 3px black"]`, "/components/0/parts/1/tokens/0/tokens/0"},
		"a token of a family":    {`{"property": "box-shadow", "tokens": ["--shadow-card"]}`, `{"property": "color", "tokens": ["--space-1"]}`, "color takes a colour token, not --space-1"},
		"a comment":              {`"value": "grid"`, `"value": "grid /*"`, "holds a comment"},
		"a url":                  {`"value": "grid"`, `"value": "url(x)"`, "url() is not a layout function"},
		"a part twice":           {`"part": "tile", "state": "hover"`, `"part": "root", "state": "base"`, "root base is described twice"},
		"a base component again": {`"name": "photo-grid"`, `"name": "button"`, "button is a base component"},
	} {
		recipes := strings.Replace(recipesDoc, c.old, c.new, 1)
		whole := strings.Replace(uiDoc, c.old, c.new, 1)
		if recipes == recipesDoc || whole == uiDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		_, errR := Decode[UIRecipes](ContractUIRecipes, []byte(recipes))
		_, errU := Decode[UI](ContractUI, []byte(whole))
		if errR == nil || !strings.Contains(errR.Error(), c.want) {
			t.Errorf("%s: recipes Decode() = %v, want an error naming %q", name, errR, c.want)
		}
		if errU == nil || !strings.Contains(errU.Error(), c.want) {
			t.Errorf("%s: ui Decode() = %v, want an error naming %q", name, errU, c.want)
		}
	}
	doc := strings.Replace(recipesDoc, `"name": "photo-grid"`, `"name": "photo-grid"`, 1)
	doc = strings.Replace(doc, `"components": [`, `"components": [{"name": "photo-grid", "purpose": "Again.", "parts": [{"part": "root", "state": "base", "tokens": [], "layout": [{"property": "display", "value": "grid"}]}]},`, 1)
	if _, err := Decode[UIRecipes](ContractUIRecipes, []byte(doc)); err == nil || !strings.Contains(err.Error(), "the component photo-grid is described twice") {
		t.Errorf("a recipe twice: Decode() = %v", err)
	}
}

// What the recipes of ygg.ui/v1 and of ygg.ui-recipes/v1 may hold is one definition, copied: the two files must not drift.
func TestTheRecipeDefinitionsOfTheTwoSchemasAreTheSame(t *testing.T) {
	defs := func(c Contract) map[string]json.RawMessage {
		name, _ := c.SchemaFile()
		raw, err := fs.ReadFile(SchemaFS(), name)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Defs map[string]json.RawMessage `json:"$defs"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Defs
	}
	ui, recipes := defs(ContractUI), defs(ContractUIRecipes)
	for _, k := range []string{"recipe", "part", "style", "layout"} {
		if recipes[k] == nil || !jsonEqual(recipes[k], string(ui[k])) {
			t.Errorf("$defs/%s of ygg.ui-recipes/v1 differs from the one of ygg.ui/v1", k)
		}
	}
}
