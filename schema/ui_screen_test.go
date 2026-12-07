package schema

import (
	"strings"
	"testing"
)

// screenDoc is the answer of one screen session: the parts of the screen the outline leaves to it.
const screenDoc = `{"id": "home", "layout": "Navigation above a grid.",
"sections": [{"name": "Grid", "content": "One tile per gallery."}],
"base_components": ["navigation", "card"], "product_components": ["photo-grid"],
"prototype": "<main class=\"ds-page\" data-component=\"photo-grid\"></main>",
"states": [{"id": "offline", "prototype": "<main class=\"ds-page\">Offline</main>"}]}`

func TestAScreenAnswerIsRead(t *testing.T) {
	s, err := Decode[UIScreen](ContractUIScreen, []byte(screenDoc))
	if err != nil {
		t.Fatalf("Decode(screen) = %v", err)
	}
	if s.ID != "home" || s.Prototype == "" || s.States[0].ID != "offline" || s.ProductComponents[0] != "photo-grid" {
		t.Errorf("screen = %+v", s)
	}
	if _, err := Decode[UIScreen](ContractUIScreen, []byte(`{"blocked": {"reason": "The recipes lack a part."}}`)); err != nil {
		t.Errorf("a blocked screen is refused: %v", err)
	}
}

// A screen session designs one screen and no other: what the outline and the recipes hold is not its to say.
func TestAScreenAnswerHoldsNoRecipeAndNoAddress(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"an address":               {`"layout"`, `"address": "/home", "layout"`, "address"},
		"a name":                   {`"layout"`, `"name": "Home", "layout"`, "name"},
		"a purpose":                {`"layout"`, `"purpose": "Lists.", "layout"`, "purpose"},
		"a recipe":                 {`"layout"`, `"components": [{"name": "tile", "purpose": "A tile.", "parts": []}], "layout"`, "components"},
		"a flow":                   {`"layout"`, `"flows": [], "layout"`, "flows"},
		"a state's requirement":    {`{"id": "offline", "prototype"`, `{"id": "offline", "requirement": "x", "prototype"`, "/states/0"},
		"a state's name":           {`{"id": "offline", "prototype"`, `{"id": "offline", "name": "Offline", "prototype"`, "/states/0"},
		"no id":                    {`"id": "home", `, ``, "id"},
		"no prototype":             {`"prototype": "<main class=\"ds-page\" data-component=\"photo-grid\"></main>"`, `"prototype": ""`, "/prototype"},
		"a state with none":        {`"prototype": "<main class=\"ds-page\">Offline</main>"`, `"prototype": ""`, "/states/0/prototype"},
		"a state id twice":         {`"states": [{"id": "offline", "prototype": "<main class=\"ds-page\">Offline</main>"}]`, `"states": [{"id": "offline", "prototype": "<main class=\"ds-page\"/>"}, {"id": "offline", "prototype": "<main class=\"ds-page\"/>"}]`, "the state offline is used twice"},
		"seven states":             {`"states": [{"id": "offline", "prototype": "<main class=\"ds-page\">Offline</main>"}]`, `"states": [` + strings.Repeat(`{"id": "a", "prototype": "<main class=\"ds-page\"/>"}, `, 6) + `{"id": "g", "prototype": "<main class=\"ds-page\"/>"}]`, "/states maxItems: got 7, want 6"},
		"an unknown base":          {`"navigation"`, `"sidebar"`, "/base_components/0"},
		"no section":               {`"sections": [{"name": "Grid", "content": "One tile per gallery."}]`, `"sections": []`, "/sections"},
		"a product name as a path": {`"photo-grid"]`, `"../x"]`, "/product_components/0"},
	} {
		doc := strings.Replace(screenDoc, c.old, c.new, 1)
		if doc == screenDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UIScreen](ContractUIScreen, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
}

// A screen answers with the prototype of every state the outline gives it: at most two failures and four states of
// the design (delta §4.2).
func TestAScreenAnswerHoldsThePrototypeOfSixStates(t *testing.T) {
	var states []string
	for _, id := range []string{"offline", "gone", "none-yet", "refused", "second-step", "third-step"} {
		states = append(states, `{"id": "`+id+`", "prototype": "<main class=\"ds-page\">x</main>"}`)
	}
	doc := strings.Replace(screenDoc, `"states": [{"id": "offline", "prototype": "<main class=\"ds-page\">Offline</main>"}]`, `"states": [`+strings.Join(states, ", ")+`]`, 1)
	s, err := Decode[UIScreen](ContractUIScreen, []byte(doc))
	if err != nil || len(s.States) != 6 {
		t.Fatalf("six states: Decode() = %v", err)
	}
	if MaxStates+MaxDesignStates != 6 {
		t.Errorf("MaxStates + MaxDesignStates = %d, and the schema of a screen's answer takes 6", MaxStates+MaxDesignStates)
	}
}
