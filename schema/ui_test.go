package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// uiDoc is a UI design of a small gallery: two screens, a flow between them and one product component.
const uiDoc = `{"title": "Gallery", "slug": "gallery", "summary": "A family sees its galleries.",
"screens": [
  {"id": "home", "name": "Home", "address": "/", "purpose": "Lists the galleries.", "layout": "Navigation above a grid.",
   "sections": [{"name": "Grid", "content": "One tile per gallery."}], "base_components": ["navigation", "card"], "product_components": ["photo-grid"],
   "prototype": "<main class=\"ds-page\" data-component=\"photo-grid\"></main>"},
  {"id": "viewer", "name": "Viewer", "address": "/galleries/summer-2026/photos/1", "purpose": "Shows one photo.", "layout": "The photo, centred.",
   "sections": [{"name": "Photo", "content": "The photo."}], "base_components": ["image"], "product_components": [],
   "prototype": "<main class=\"ds-page\"></main>"}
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
		"a screen without a prototype":       {`"prototype": "<main class=\"ds-page\"></main>"`, `"prototype": ""`, "/screens/1/prototype"},
		"an id that is a path":               {`"id": "viewer"`, `"id": "../viewer"`, "/screens/1/id"},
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

const expiredState = `{"id": "expired", "name": "Expired link", "requirement": "A link that has expired shows a notice.", "prototype": "<main class=\"ds-page\"></main>"}`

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
		"no prototype":     {with(strings.Replace(expiredState, `"prototype": "<main class=\"ds-page\"></main>"`, `"prototype": ""`, 1)), "prototype"},
	} {
		if _, err := Decode[UI](ContractUI, []byte(c.doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
}

// briefedDoc is uiDoc as the join of a design in three stages writes it: the shells of the outline, each screen's
// brief and shell, and a state of each kind on the viewer.
func briefedDoc(t *testing.T) string {
	t.Helper()
	doc := uiDoc
	for _, r := range []struct{ old, new string }{
		{`"screens": [`, `"shells": [{"name": "site", "header": "<nav class=\"ds-nav\"><a href=\"home.html\">Galleries</a></nav>", "footer": "<footer><p>Example Studio</p></footer>"}], "screens": [`},
		{`"purpose": "Lists the galleries.",`, `"purpose": "Lists the galleries.", "first_read": "The galleries, the newest first.", "primary_action": "Open a gallery.", "density": "balanced", "shell": "site",`},
		{`"purpose": "Shows one photo.",`, `"purpose": "Shows one photo.", "first_read": "The photo.", "density": "spacious", "states": [` + expiredState + `, ` + noPhotosState + `],`},
	} {
		next := strings.Replace(doc, r.old, r.new, 1)
		if next == doc {
			t.Fatalf("briefedDoc: %q is not in uiDoc", r.old)
		}
		doc = next
	}
	return doc
}

const noPhotosState = `{"id": "no-photos", "kind": "empty", "name": "No photos yet", "prototype": "<main class=\"ds-page\"></main>"}`

// The joined design carries what the outline decided (delta §4.2 and §9.4): each screen's brief and the name of its
// shell, the shells once, and each state's kind. Its Check holds the outline's rules.
func TestTheJoinedDesignCarriesTheBriefTheShellsAndTheKinds(t *testing.T) {
	doc := briefedDoc(t)
	u, err := Decode[UI](ContractUI, []byte(doc))
	if err != nil {
		t.Fatalf("Decode(ui) = %v", err)
	}
	home, viewer := u.Screens[0], u.Screens[1]
	if home.FirstRead != "The galleries, the newest first." || home.PrimaryAction != "Open a gallery." || home.Density != "balanced" || home.Shell != "site" {
		t.Errorf("home = %+v", home)
	}
	if viewer.FirstRead != "The photo." || viewer.PrimaryAction != "" || viewer.Density != "spacious" || viewer.Shell != "" {
		t.Errorf("viewer = %+v", viewer)
	}
	if len(u.Shells) != 1 || u.Shells[0].Name != "site" || u.Shells[0].Header == "" || u.Shells[0].Footer == "" {
		t.Errorf("shells = %+v", u.Shells)
	}
	if st := viewer.States; len(st) != 2 || st[0].Kind != "" || !st[0].IsFailure() || st[1].Kind != StateEmpty || st[1].IsFailure() || st[1].Requirement != "" {
		t.Errorf("states = %+v", viewer.States)
	}
	// What Odin writes from the type is a document of the contract: a state of the design holds no empty requirement.
	out, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Decode[UI](ContractUI, out); err != nil || !reflect.DeepEqual(again, u) {
		t.Errorf("the design written again: Decode() = %v\n%s", err, out)
	}

	state := func(id, kind string) string {
		return `{"id": "` + id + `", "kind": "` + kind + `", "name": "A state", "prototype": "<main class=\"ds-page\"></main>"}`
	}
	failure := func(id string) string {
		return strings.Replace(strings.Replace(expiredState, `"expired"`, `"`+id+`"`, 1), `"name"`, `"kind": "failure", "name"`, 1)
	}
	states := `"states": [` + expiredState + `, ` + noPhotosState + `]`
	with := func(list ...string) string {
		return strings.Replace(doc, states, `"states": [`+strings.Join(list, ", ")+`]`, 1)
	}
	for name, c := range map[string]struct{ doc, want string }{
		"a shell the list lacks":        {strings.Replace(doc, `"shell": "site"`, `"shell": "admin"`, 1), "/screens/0/shell: screen home names the shell admin, which the design's shells do not list"},
		"a shell named twice":           {strings.Replace(doc, `"shells": [`, `"shells": [{"name": "site", "header": "<nav>x</nav>"}, `, 1), "/shells/1/name: the shell site is listed twice"},
		"a shell that is not markup":    {strings.Replace(doc, `<nav class=\"ds-nav\">`, `<nav onclick=\"alert(1)\">`, 1), "/shells/0/header: <nav> may not have the attribute onclick"},
		"a shell link to no screen":     {strings.Replace(doc, `href=\"home.html\"`, `href=\"checkout.html\"`, 1), "/shells/0/header: href"},
		"a footer with a script":        {strings.Replace(doc, `<footer><p>Example Studio</p></footer>`, `<script>alert(1)</script>`, 1), "/shells/0/footer: <script> is not an element a prototype may use"},
		"an unknown density":            {strings.Replace(doc, `"density": "balanced"`, `"density": "airy"`, 1), "/screens/0/density"},
		"a brief with no first_read":    {strings.Replace(doc, `"first_read": "The photo.", `, ``, 1), "/screens/1/first_read: the screen viewer has no first_read"},
		"an action with no brief":       {strings.Replace(doc, `"first_read": "The galleries, the newest first.", "primary_action": "Open a gallery.", "density": "balanced",`, `"primary_action": "Open a gallery.",`, 1), "/screens/0/first_read: the screen home has no first_read"},
		"a brief with no density":       {strings.Replace(doc, ` "density": "spacious",`, ``, 1), "/screens/1/density: the screen viewer has no density"},
		"an empty first_read":           {strings.Replace(doc, `"first_read": "The photo."`, `"first_read": ""`, 1), "/screens/1/first_read"},
		"an unknown kind":               {with(state("loading", "loading")), "/screens/1/states/0/kind"},
		"a failure with no requirement": {with(strings.Replace(failure("gone"), `"requirement": "A link that has expired shows a notice.", `, ``, 1)), "requirement"},
		"a third failure":               {with(expiredState, failure("gone"), failure("locked")), "/screens/1/states: the screen viewer holds 3 failure states, at most 2"},
		"a fifth state of the design":   {with(state("a", "empty"), state("b", "error"), state("c", "step"), state("d", "step"), state("e", "step")), "/screens/1/states: the screen viewer holds 5 states of the kinds empty, error and step, at most 4"},
		"a seventh state":               {with(expiredState, failure("gone"), state("a", "empty"), state("b", "error"), state("c", "step"), state("d", "step"), state("e", "step")), "/screens/1/states"},
	} {
		if c.doc == doc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UI](ContractUI, []byte(c.doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
	if u, err := Decode[UI](ContractUI, []byte(with(expiredState, failure("gone"), state("a", "empty"), state("b", "error"), state("c", "step"), state("d", "step")))); err != nil || len(u.Screens[1].States) != 6 {
		t.Errorf("two failures and four states of the design: Decode() = %v", err)
	}

	// Check holds the rules for a design that no JSON Schema read.
	u.Screens[0].Density, u.Screens[1].Shell = "airy", "admin"
	u.Screens[1].States = []State{{ID: "a", Kind: "loading", Name: "A", Prototype: "<main class=\"ds-page\"/>"}, {ID: "b", Kind: "failure", Name: "B", Prototype: "<main class=\"ds-page\"/>"}, {ID: "c", Name: "C", Prototype: "<main class=\"ds-page\"/>"}}
	u.Shells = append(u.Shells, Shell{Name: "a", Header: "<nav/>"}, Shell{Name: "b", Header: "<nav/>"}, Shell{Name: "c", Header: "<nav/>"}, Shell{Name: "d"})
	err = u.Check()
	for _, want := range []string{
		"/screens/0/density: airy is not a density of the screen home: use one of compact, balanced, spacious",
		"/screens/1/shell: screen viewer names the shell admin, which the design's shells do not list",
		"/screens/1/states/0/kind: loading is not a kind of state: use one of failure, empty, error, step",
		"/screens/1/states/1/requirement: the failure state b has no requirement: quote the words of the specification that call for it",
		"/screens/1/states/2/requirement: the failure state c has no requirement",
		"/shells: the design holds 5 shells, at most 4",
		"/shells/4/header: the shell d has no header",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check() = %v, want %q", err, want)
		}
	}
}

// A design written before the brief, the shells and the kinds is still a document of ygg.ui/v1: the new fields are
// optional, and a state with no kind is a failure, as every state was. So a kept run and a published ui.json are read.
func TestADesignWithNoBriefNoShellAndNoKindIsStillRead(t *testing.T) {
	doc := strings.Replace(uiDoc, `"sections": [{"name": "Photo"`, `"states": [`+expiredState+`], "sections": [{"name": "Photo"`, 1)
	u, err := Decode[UI](ContractUI, []byte(doc))
	if err != nil {
		t.Fatalf("Decode(an older design) = %v", err)
	}
	if _, err := Decode[UI](ContractUI, []byte(withNone(t, uiDoc, "screens"))); err == nil || !strings.Contains(err.Error(), "/screens") {
		t.Errorf("no screen: Decode() = %v, want an error naming /screens", err)
	}
	if u.Shells != nil || u.Screens[0].FirstRead != "" || u.Screens[0].Density != "" || u.Screens[0].Shell != "" {
		t.Errorf("an older design gained a brief or a shell: %+v", u)
	}
	if st := u.Screens[1].States[0]; st.Kind != "" || !st.IsFailure() || st.Requirement == "" {
		t.Errorf("state = %+v, want a failure with its requirement", st)
	}
	out, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if json.Unmarshal([]byte(doc), &want) != nil || json.Unmarshal(out, &got) != nil || !reflect.DeepEqual(want, got) {
		t.Errorf("the round trip changed an older design:\n in: %s\nout: %s", doc, out)
	}
	none := strings.Replace(doc, `"requirement": "A link that has expired shows a notice.", `, ``, 1)
	if _, err := Decode[UI](ContractUI, []byte(none)); err == nil || !strings.Contains(err.Error(), "requirement") {
		t.Errorf("a state with no kind and no requirement: Decode() = %v, want the requirement named", err)
	}
}
