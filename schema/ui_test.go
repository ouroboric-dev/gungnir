package schema

import (
	"strings"
	"testing"
)

// uiDoc is a UI design of a small gallery: two screens, a flow between them and one product component.
const uiDoc = `{"title": "Gallery", "slug": "gallery", "summary": "A family sees its galleries.",
"screens": [
  {"id": "home", "name": "Home", "address": "/", "purpose": "Lists the galleries.", "layout": "Navigation above a grid.",
   "sections": [{"name": "Grid", "content": "One tile per gallery."}], "base_components": ["navigation", "card"], "product_components": ["photo-grid"],
   "prototype": "<main data-component=\"photo-grid\"></main>"},
  {"id": "viewer", "name": "Viewer", "address": "/galleries/summer-2026/photos/1", "purpose": "Shows one photo.", "layout": "The photo, centred.",
   "sections": [{"name": "Photo", "content": "The photo."}], "base_components": ["image"], "product_components": [],
   "prototype": "<main></main>"}
],
"flows": [{"from": "home", "to": "viewer", "action": "Press a photo."}],
"components": [
  {"name": "photo-grid", "purpose": "The photos of a gallery.", "parts": [
    {"part": "root", "state": "base", "tokens": [{"property": "gap", "tokens": ["--space-2"]}, {"property": "padding", "tokens": ["--space-3", "--space-4"]}],
     "layout": [{"property": "display", "value": "grid"}, {"property": "grid-template-columns", "value": "repeat(auto-fill, minmax(160px, 1fr))"}]},
    {"part": "tile", "state": "hover", "tokens": [{"property": "box-shadow", "tokens": ["--shadow-card"]}], "layout": []}
  ]}
]}`

func TestAUIDesignIsRead(t *testing.T) {
	u, err := Decode[UI](ContractUI, []byte(uiDoc))
	if err != nil {
		t.Fatalf("Decode(ui) = %v", err)
	}
	if len(u.Screens) != 2 || u.Screens[0].Prototype == "" || u.Components[0].Parts[0].Tokens[1].Tokens[1] != "--space-4" {
		t.Errorf("ui = %+v", u)
	}
	if _, err := Decode[UI](ContractUI, []byte(`{"blocked": {"reason": "The spec names no screen."}}`)); err != nil {
		t.Errorf("a blocked UI design is refused: %v", err)
	}
}

// A recipe names tokens of the token contract, never a literal (delta §4.2): a style property takes only tokens of
// its own family, and a layout value holds no colour, no function that loads or computes one and no token.
func TestAUIDesignWhoseRecipeIsNotMadeOfContractTokensIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"a literal in place of a token":      {`"tokens": ["--shadow-card"]`, `"tokens": ["0 0 3px black"]`, "/components/0/parts/1/tokens/0/tokens/0"},
		"a token that is not the contract's": {`"--shadow-card"`, `"--shadow-huge"`, "--shadow-huge is not a token of the contract"},
		"a logo colour":                      {`{"property": "box-shadow", "tokens": ["--shadow-card"]}`, `{"property": "color", "tokens": ["--color-brand-1"]}`, "--color-brand-1 is not a token of the contract"},
		"a token of another family":          {`{"property": "box-shadow", "tokens": ["--shadow-card"]}`, `{"property": "color", "tokens": ["--space-1"]}`, "color takes a colour token, not --space-1"},
		"two tokens where one goes":          {`"tokens": ["--shadow-card"]`, `"tokens": ["--shadow-card", "--shadow-overlay"]`, "box-shadow takes at most 1 token"},
		"a style property as layout":         {`{"property": "display", "value": "grid"}`, `{"property": "color", "value": "red"}`, "/components/0/parts/0/layout/0/property"},
		"a value that opens a comment":       {`"value": "grid"`, `"value": "grid /*"`, "holds a comment"},
		"a value that closes a comment":      {`"value": "grid"`, `"value": "grid */"`, "holds a comment"},
		"a bracket left open":                {`"value": "grid"`, `"value": "calc(1px"`, "brackets do not pair"},
		"a bracket closed first":             {`"value": "grid"`, `"value": "1px) calc(2px"`, "brackets do not pair"},
		"a url in a layout value":            {`"value": "grid"`, `"value": "url(x)"`, "url() is not a layout function"},
		"a token in a layout value":          {`"value": "grid"`, `"value": "var(--space-1)"`, "/components/0/parts/0/layout/0/value"},
		"a value that leaves the rule":       {`"value": "grid"`, `"value": "grid; color: red"`, "/components/0/parts/0/layout/0/value"},
		"a part and state named twice":       {`"part": "tile", "state": "hover"`, `"part": "root", "state": "base"`, "root base is described twice"},
		"a rule that says nothing":           {`"tokens": [{"property": "box-shadow", "tokens": ["--shadow-card"]}], "layout": []`, `"tokens": [], "layout": []`, "tile hover names no token and no layout"},
		"a base component made again":        {`"name": "photo-grid", "purpose"`, `"name": "button", "purpose"`, "button is a base component"},
		"a screen named twice":               {`"id": "viewer"`, `"id": "home"`, "the screen id home is used twice"},
		"a flow to nowhere":                  {`"to": "viewer"`, `"to": "checkout"`, "the flow names checkout, which is no screen"},
		"a component no recipe makes":        {`"product_components": []`, `"product_components": ["lightbox"]`, "screen viewer uses lightbox, which no recipe describes"},
		"a screen without a prototype":       {`"prototype": "<main></main>"`, `"prototype": ""`, "/screens/1/prototype"},
		"an id that is a path":               {`"id": "viewer"`, `"id": "../viewer"`, "/screens/1/id"},
		"no screen":                          {`"flows"`, `"screens": [], "flows"`, "/screens"},
	} {
		doc := strings.Replace(uiDoc, c.old, c.new, 1)
		if doc == uiDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UI](ContractUI, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
}

// The condition of a node: it runs only when the spec it reads names a leaf of a UI realm (delta §4.2).
func TestANodeThatRunsForUIRealmsOnlyReadsTheSpec(t *testing.T) {
	spec := "  - { id: spec, kind: agent, role: planner, prompt: s.md, scratch: true, output: ygg.spec/v1 }\n"
	g, err := ParseGraph("graph.yaml", typed(spec+
		"  - { id: ui-design, kind: agent, role: planner, prompt: u.md, scratch: true, when: ui-realm, input: [spec, design_input], output: ygg.ui/v1 }\n"))
	if err != nil {
		t.Fatalf("ParseGraph() = %v", err)
	}
	if g.Nodes[1].When != WhenUIRealm {
		t.Errorf("When = %q", g.Nodes[1].When)
	}
	for name, c := range map[string]struct{ nodes, want string }{
		"no spec among its inputs": {spec + "  - { id: ui-design, kind: agent, role: planner, prompt: u.md, scratch: true, when: ui-realm, input: [design_input], output: ygg.ui/v1 }\n",
			"node ui-design: when: ui-realm needs an input whose output is ygg.spec/v1"},
		"another condition":     {spec + "  - { id: ui-design, kind: agent, role: planner, prompt: u.md, scratch: true, when: always, input: [spec], output: ygg.ui/v1 }\n", "when"},
		"a condition on a gate": {spec + "  - { id: g, kind: gate, gate: spec, when: ui-realm }\n", "when"},
	} {
		if _, err := ParseGraph("graph.yaml", typed(c.nodes)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ParseGraph() = %v, want an error containing %q", name, err, c.want)
		}
	}
}

// A screen's address is a path the built app can show: concrete, free of parameters and of the paths the factory
// keeps (delta §4.2).
func TestUIRefusesAForbiddenAddress(t *testing.T) {
	long := "/" + strings.Repeat("a", 200)
	for name, c := range map[string]struct{ address, want string }{
		"no leading slash":     {"galleries", "/screens/1/address"},
		"empty":                {"", "/screens/1/address"},
		"a double slash":       {"//example.test/x", "must not start with //"},
		"the api prefix":       {"/api", "must not start with /api"},
		"a path under the api": {"/api/galleries", "must not start with /api"},
		"the api with a query": {"/api?x=1", "must not start with /api"},
		"the styleguide":       {"/styleguide", "must not be /styleguide"},
		"the styleguide again": {"/styleguide?x=1", "must not be /styleguide"},
		"a route parameter":    {"/galleries/:id", "/screens/1/address"},
		"a template parameter": {"/galleries/{id}", "/screens/1/address"},
		"a fragment":           {"/galleries#top", "/screens/1/address"},
		"a space":              {"/my galleries", "/screens/1/address"},
		"a dot segment":        {"/galleries/../admin", "dot segment"},
		"a scheme":             {"https://example.test/", "/screens/1/address"},
		"over 200 characters":  {long, "/screens/1/address"},
	} {
		doc := strings.Replace(uiDoc, `"/galleries/summer-2026/photos/1"`, `"`+c.address+`"`, 1)
		if _, err := Decode[UI](ContractUI, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
	for _, ok := range []string{"/home", "/galleries?sort=new&page=2", "/api-docs", "/apis", "/styleguides", "/a.b_c~d-e/1"} {
		doc := strings.Replace(uiDoc, `"/galleries/summer-2026/photos/1"`, `"`+ok+`"`, 1)
		if _, err := Decode[UI](ContractUI, []byte(doc)); err != nil {
			t.Errorf("address %q: Decode() = %v", ok, err)
		}
	}
}

func TestUIRefusesARepeatedAddress(t *testing.T) {
	doc := strings.Replace(uiDoc, `"/galleries/summer-2026/photos/1"`, `"/"`, 1)
	if _, err := Decode[UI](ContractUI, []byte(doc)); err == nil || !strings.Contains(err.Error(), "the address / is used twice") {
		t.Errorf("Decode() = %v, want the repeated address named", err)
	}
	doc = strings.Replace(uiDoc, ` "address": "/",`, "", 1)
	if _, err := Decode[UI](ContractUI, []byte(doc)); err == nil || !strings.Contains(err.Error(), "address") {
		t.Errorf("a screen with no address: Decode() = %v", err)
	}
}

const expiredState = `{"id": "expired", "name": "Expired link", "requirement": "A link that has expired shows a notice.", "prototype": "<main></main>"}`

func TestAScreenHoldsAtMostTwoFailureStates(t *testing.T) {
	with := func(states ...string) string {
		return strings.Replace(uiDoc, `"sections": [{"name": "Photo"`, `"states": [`+strings.Join(states, ",")+`], "sections": [{"name": "Photo"`, 1)
	}
	other := strings.Replace(expiredState, `"expired"`, `"gone"`, 1)
	third := strings.Replace(expiredState, `"expired"`, `"locked"`, 1)
	u, err := Decode[UI](ContractUI, []byte(with(expiredState, other)))
	if err != nil || len(u.Screens[1].States) != 2 || u.Screens[1].States[0].Requirement == "" || u.Screens[1].States[0].Prototype == "" {
		t.Fatalf("two states: Decode() = %v, %+v", err, u.Screens[1].States)
	}
	for name, c := range map[string]struct{ doc, want string }{
		"three states":     {with(expiredState, other, third), "/screens/1/states"},
		"a state id twice": {with(expiredState, expiredState), "the state expired of the screen viewer is used twice"},
		"no requirement":   {with(strings.Replace(expiredState, `"requirement": "A link that has expired shows a notice.", `, "", 1)), "requirement"},
		"no prototype":     {with(strings.Replace(expiredState, `"prototype": "<main></main>"`, `"prototype": ""`, 1)), "prototype"},
	} {
		if _, err := Decode[UI](ContractUI, []byte(c.doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
}
