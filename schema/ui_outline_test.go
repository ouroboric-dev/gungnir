package schema

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// outlineHeader and outlineFooter are the shell of a small studio site, as the JSON of the outline holds them: a
// navigation above the page and a contact line below it.
const (
	outlineHeader = `<header><nav class=\"ds-nav\" data-component=\"navigation\"><img class=\"ds-image\" src=\"logo/logo.svg\" alt=\"Example Studio\"/><a href=\"home.html\">Galleries</a><a href=\"#contact\">Contact</a></nav></header>`
	outlineFooter = `<footer id=\"contact\"><p>Write to Example Studio.</p></footer>`
	outlineShells = `"shells": [{"name": "site", "header": "` + outlineHeader + `", "footer": "` + outlineFooter + `"}],`
)

// outlineDoc is the outline of a small studio site: one shell, two screens with their briefs, a flow to a screen the
// project already has, and two product components.
const outlineDoc = `{"title": "Example Studio", "slug": "example-studio", "summary": "A studio shows its galleries.",
` + outlineShells + `
"screens": [
  {"id": "home", "name": "Home", "address": "/", "purpose": "Lists the galleries.", "components": ["photo-grid"],
   "first_read": "The galleries of the studio, the newest first.", "primary_action": "Open a gallery.", "density": "balanced", "shell": "site",
   "states": [{"id": "offline", "kind": "failure", "name": "Offline", "requirement": "When the list cannot load, a notice says so."}]},
  {"id": "viewer", "name": "Viewer", "address": "/galleries/summer-2026/photos/1", "purpose": "Shows one photo.", "components": ["photo-grid", "caption"],
   "first_read": "The photo, as large as the window allows.", "primary_action": "", "density": "spacious", "shell": ""}
],
"flows": [
  {"from": "home", "to": "viewer", "action": "Press a photo."},
  {"from": "viewer", "to": "#existing-contact", "action": "Press the contact link."}
],
"components": [
  {"name": "photo-grid", "purpose": "The photos of a gallery."},
  {"name": "caption", "purpose": "The words under a photo."}
]}`

func TestAnOutlineIsRead(t *testing.T) {
	o, err := Decode[UIOutline](ContractUIOutline, []byte(outlineDoc))
	if err != nil {
		t.Fatalf("Decode(outline) = %v", err)
	}
	if len(o.Screens) != 2 || o.Screens[0].States[0].Requirement == "" || len(o.Shells) != 1 || o.Components[1].Name != "caption" {
		t.Errorf("outline = %+v", o)
	}
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(`{"blocked": {"reason": "The spec names no screen."}}`)); err != nil {
		t.Errorf("a blocked outline is refused: %v", err)
	}
}

// The outline is checked before any later session runs, so what the join could not fix later is refused here.
func TestTheOutlineRefusesWhatTheJoinCouldNotFix(t *testing.T) {
	state := `{"id": "offline", "kind": "failure", "name": "Offline", "requirement": "When the list cannot load, a notice says so."}`
	for name, c := range map[string]struct{ old, new, want string }{
		"a screen id twice":             {`"id": "viewer"`, `"id": "home"`, "the screen id home is used twice"},
		"an address twice":              {`"/galleries/summer-2026/photos/1"`, `"/"`, "the address / is used twice"},
		"the api prefix":                {`"/galleries/summer-2026/photos/1"`, `"/api/photos"`, "must not start with /api"},
		"a dot segment":                 {`"/galleries/summer-2026/photos/1"`, `"/a/../b"`, "dot segment"},
		"a screen with no address":      {` "address": "/",`, ``, "address"},
		"a flow to an unknown screen":   {`"to": "viewer"`, `"to": "checkout"`, "the flow names checkout, which is no screen"},
		"a flow from an unknown screen": {`"from": "home"`, `"from": "checkout"`, "the flow names checkout, which is no screen"},
		"a component no recipe names":   {`"components": ["photo-grid", "caption"]`, `"components": ["photo-grid", "lightbox"]`, "screen viewer uses lightbox, which the outline's components do not list"},
		"a component listed twice":      {`{"name": "caption", "purpose"`, `{"name": "photo-grid", "purpose"`, "the component photo-grid is listed twice"},
		"a base component made again":   {`{"name": "caption", "purpose"`, `{"name": "button", "purpose"`, "button is a base component"},
		"a state id twice":              {`"states": [` + state + `]`, `"states": [` + state + `, ` + state + `]`, "the state offline of the screen home is used twice"},
		"three states":                  {`"states": [` + state + `]`, `"states": [` + state + `, ` + strings.Replace(state, "offline", "gone", 1) + `, ` + strings.Replace(state, "offline", "locked", 1) + `]`, "/screens/0/states"},
		"a state with no requirement":   {`, "requirement": "When the list cannot load, a notice says so."`, ``, "requirement"},
		"no shells":                     {outlineShells, ``, "shells"},
		"an id that is a path":          {`"id": "viewer"`, `"id": "../viewer"`, "/screens/1/id"},
		"a flow to a path":              {`"to": "viewer"`, `"to": "#other-viewer"`, "/flows/0/to"},
	} {
		doc := strings.Replace(outlineDoc, c.old, c.new, 1)
		if doc == outlineDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
}

func TestTheOutlineListsEveryProblem(t *testing.T) {
	doc := strings.Replace(outlineDoc, `"id": "viewer"`, `"id": "home"`, 1)
	doc = strings.Replace(doc, `"to": "viewer"`, `"to": "checkout"`, 1)
	_, err := Decode[UIOutline](ContractUIOutline, []byte(doc))
	if err == nil || !strings.Contains(err.Error(), "used twice") || !strings.Contains(err.Error(), "no screen") {
		t.Errorf("Decode() = %v, want both problems listed", err)
	}
}

// A screen of the outline holds its brief (what a person must see first, the one action, the density) and names the
// shell Odin writes around its prototype, or none (delta §4.2). The joined design carries the same.
func TestAScreenNamesItsBriefAndItsShell(t *testing.T) {
	o, err := Decode[UIOutline](ContractUIOutline, []byte(outlineDoc))
	if err != nil {
		t.Fatalf("Decode(outline) = %v", err)
	}
	home, viewer := o.Screens[0], o.Screens[1]
	if home.FirstRead != "The galleries of the studio, the newest first." || home.PrimaryAction != "Open a gallery." || home.Density != "balanced" || home.Shell != "site" {
		t.Errorf("home = %+v", home)
	}
	if viewer.FirstRead == "" || viewer.PrimaryAction != "" || viewer.Density != "spacious" || viewer.Shell != "" {
		t.Errorf("viewer = %+v", viewer)
	}
	if len(o.Shells) != 1 || o.Shells[0].Name != "site" || !strings.HasPrefix(o.Shells[0].Header, "<header>") || !strings.HasPrefix(o.Shells[0].Footer, "<footer") {
		t.Errorf("shells = %+v", o.Shells)
	}
	if !slices.Equal(Densities(), []string{"compact", "balanced", "spacious"}) {
		t.Errorf("Densities() = %v", Densities())
	}
	second := `{"name": "admin", "header": "<nav>Admin</nav>"}`
	shells := func(list ...string) string { return `"shells": [` + strings.Join(list, ", ") + `],` }
	site := strings.TrimSuffix(strings.TrimPrefix(outlineShells, `"shells": [`), `],`)
	for name, c := range map[string]struct{ old, new, want string }{
		"no first_read":           {` "first_read": "The galleries of the studio, the newest first.",`, ``, "first_read"},
		"an empty first_read":     {`"first_read": "The galleries of the studio, the newest first."`, `"first_read": ""`, "/screens/0/first_read"},
		"a first_read of a page":  {`"first_read": "The galleries of the studio, the newest first."`, `"first_read": "` + strings.Repeat("a", 301) + `"`, "/screens/0/first_read"},
		"no primary_action":       {` "primary_action": "",`, ``, "primary_action"},
		"no density":              {` "density": "balanced",`, ``, "density"},
		"an unknown density":      {`"density": "balanced"`, `"density": "airy"`, "/screens/0/density"},
		"no shell named":          {`, "shell": ""`, ``, "shell"},
		"a shell the list lacks":  {`"shell": "site"`, `"shell": "admin"`, "/screens/0/shell: screen home names the shell admin, which the outline's shells do not list"},
		"a shell with no list":    {outlineShells, `"shells": [],`, "screen home names the shell site, which the outline's shells do not list"},
		"a shell named twice":     {outlineShells, shells(site, site), "/shells/1/name: the shell site is listed twice"},
		"five shells":             {outlineShells, shells(site, second, strings.Replace(second, "admin", "family", 1), strings.Replace(second, "admin", "guest", 1), strings.Replace(second, "admin", "print", 1)), "/shells"},
		"a shell name of a path":  {`{"name": "site"`, `{"name": "../site"`, "/shells/0/name"},
		"a shell with no header":  {`"header": "` + outlineHeader + `", `, ``, "header"},
		"the shell as prose":      {outlineShells, outlineShells + ` "shell": "A top bar with the studio name, above the page.",`, "shell"},
		"a brief under one field": {`"density": "balanced"`, `"brief": {"density": "balanced"}`, "/screens/0"},
	} {
		doc := strings.Replace(outlineDoc, c.old, c.new, 1)
		if doc == outlineDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
	// Four shells are the most, and a screen may name any of them.
	four := strings.Replace(outlineDoc, outlineShells, shells(site, second, strings.Replace(second, "admin", "family", 1), strings.Replace(second, "admin", "guest", 1)), 1)
	four = strings.Replace(four, `"density": "spacious", "shell": ""`, `"density": "compact", "shell": "guest"`, 1)
	if o, err := Decode[UIOutline](ContractUIOutline, []byte(four)); err != nil || o.Screens[1].Shell != "guest" || o.Screens[1].Density != "compact" {
		t.Errorf("four shells: Decode() = %v", err)
	}

	// Check holds the rules for an outline that no JSON Schema read, and says how to mend each.
	o.Screens[0].FirstRead, o.Screens[1].Density, o.Screens[1].Shell = "", "airy", "admin"
	o.Shells = append(o.Shells, Shell{Name: "a", Header: "<nav/>"}, Shell{Name: "b", Header: "<nav/>"}, Shell{Name: "c", Header: "<nav/>"}, Shell{Name: "d"})
	err = o.Check()
	for _, want := range []string{
		"/screens/0/first_read: the screen home has no first_read: say in one sentence what a person must see first",
		"/screens/1/density: airy is not a density of the screen viewer: use one of compact, balanced, spacious",
		"/screens/1/shell: screen viewer names the shell admin, which the outline's shells do not list",
		"/shells: the outline holds 5 shells, at most 4",
		"/shells/4/header: the shell d has no header",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check() = %v, want %q", err, want)
		}
	}
	o.Screens[1].Density = ""
	if err := o.Check(); err == nil || !strings.Contains(err.Error(), "/screens/1/density: the screen viewer has no density: use one of compact, balanced, spacious") {
		t.Errorf("Check() = %v, want the missing density named", err)
	}
}

// A shell's header and footer are prototype markup (delta §4.2): Check reads them under the rules of a prototype,
// with the outline's own screens as the pages a link may go to. It has no design input, so it does not know the
// classes: CheckShell reads one header or footer with them.
func TestAShellIsPrototypeMarkup(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"a script":                       {outlineHeader, `<script>alert(1)</script>`, "/shells/0/header: <script> is not an element a prototype may use"},
		"a style attribute":              {outlineHeader, `<nav style=\"color:red\">x</nav>`, "/shells/0/header: <nav> may not have the attribute style"},
		"a handler":                      {outlineHeader, `<nav onclick=\"alert(1)\">x</nav>`, "/shells/0/header: <nav> may not have the attribute onclick"},
		"a link outside":                 {outlineHeader, `<nav><a href=\"https://example.com/\">x</a></nav>`, "/shells/0/header: href \"https://example.com/\": a link goes to a place on the page (#id) or to the page of a screen (<id>.html)"},
		"a link to no screen":            {outlineHeader, `<nav><a href=\"checkout.html\">x</a></nav>`, "/shells/0/header: href \"checkout.html\""},
		"markup that is not well formed": {outlineHeader, `<nav>one<br></nav>`, "/shells/0/header: the markup is not well-formed XHTML"},
		"a product component":            {outlineHeader, `<nav data-component=\"photo-grid\">x</nav>`, "/shells/0/header: data-component photo-grid is not a base component: a shell is around every screen that names it, so it shows base components only"},
		"a part of a recipe":             {outlineHeader, `<nav><span data-part=\"tile\">x</span></nav>`, "/shells/0/header: data-part tile is no part of the recipe of a component around it"},
		"an empty header":                {outlineHeader, ``, "/shells/0/header"},
		"a picture from outside":         {outlineFooter, `<footer><img src=\"//example.com/a.png\" alt=\"x\"/></footer>`, "/shells/0/footer: src \"//example.com/a.png\": a picture is one of"},
		"a footer with a stylesheet":     {outlineFooter, `<link rel=\"stylesheet\" href=\"x.css\"/>`, "/shells/0/footer: <link> is not an element a prototype may use"},
	} {
		doc := strings.Replace(outlineDoc, c.old, c.new, 1)
		if doc == outlineDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
	for name, c := range map[string]struct{ old, new string }{
		"a link to a place on a screen": {outlineHeader, `<nav><a href=\"viewer.html#top\">x</a></nav>`},
		"a class of any name":           {outlineHeader, `<nav class=\"hero\">x</nav>`},
		"no footer":                     {`, "footer": "` + outlineFooter + `"`, ``},
		"an empty footer":               {outlineFooter, ``},
	} {
		doc := strings.Replace(outlineDoc, c.old, c.new, 1)
		if doc == outlineDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err != nil {
			t.Errorf("%s: Decode() = %v", name, err)
		}
	}
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(withNone(t, outlineDoc, "screens"))); err == nil || !strings.Contains(err.Error(), "/screens") {
		t.Errorf("no screen: Decode() = %v, want an error naming /screens", err)
	}

	// With the design input, Odin reads each header and footer again: the classes are the reference's.
	ctx := PrototypeContext{Classes: []string{"ds-nav", "ds-image", "ds-page"}, Screens: []string{"home", "viewer"},
		Parts: map[string][]string{"photo-grid": {"root", "tile"}}, ProductComponents: []string{"photo-grid"}}
	header := strings.ReplaceAll(outlineHeader, `\"`, `"`)
	r := CheckShell(header, ctx)
	if len(r.Problems) != 0 || !strings.Contains(r.Body, `<a href="home.html">Galleries</a>`) || strings.Contains(r.Body, "/>") || len(r.Shown) != 0 {
		t.Errorf("CheckShell(header) = %+v", r)
	}
	for name, c := range map[string]struct{ markup, want string }{
		"a class of its own":                     {`<nav class="hero">x</nav>`, "the class hero is not one of the reference's components.css"},
		"a product component the context knows":  {`<nav data-component="photo-grid">x</nav>`, "data-component photo-grid is not a base component"},
		"a part of a recipe the context knows":   {`<div data-component="card"><span data-part="tile">x</span></div>`, "data-part tile is no part of the recipe of a component around it"},
		"a link to no screen of the context":     {`<a href="checkout.html">x</a>`, "href"},
		"markup that closes the page it is in":   {`</body><body><nav>x</nav>`, "well-formed"},
		"a picture that is not the design's own": {`<img src="hero.png" alt="x"/>`, "a picture is one of"},
	} {
		if r := CheckShell(c.markup, ctx); !slices.ContainsFunc(r.Problems, func(p string) bool { return strings.Contains(p, c.want) }) {
			t.Errorf("%s: Problems = %q, want one holding %q", name, r.Problems, c.want)
		}
	}
	// The check of a prototype still shows a product component the screen lists. A prototype is one main in the page
	// frame, which a shell is not.
	if r := CheckPrototype(`<main class="ds-page"><div data-component="photo-grid"><p data-part="tile">x</p></div></main>`, ctx); len(r.Problems) != 0 || !slices.Equal(r.Shown, []string{"photo-grid"}) {
		t.Errorf("CheckPrototype() = %+v", r)
	}
}

// A state has a kind (delta §4.2). A failure is as before: the specification names it, it holds the requirement, and
// a screen has at most two. An empty list, an error after a submit and a later step are states of the design only:
// they need no requirement, and a screen has at most four.
func TestOnlyFailureStatesNeedARequirement(t *testing.T) {
	failure := `{"id": "offline", "kind": "failure", "name": "Offline", "requirement": "When the list cannot load, a notice says so."}`
	state := func(id, kind string) string { return `{"id": "` + id + `", "kind": "` + kind + `", "name": "A state"}` }
	with := func(states ...string) string {
		return strings.Replace(outlineDoc, `"states": [`+failure+`]`, `"states": [`+strings.Join(states, ", ")+`]`, 1)
	}
	gone := strings.Replace(failure, "offline", "gone", 1)
	full := with(failure, gone, state("none-yet", "empty"), state("refused", "error"), state("second-step", "step"), state("third-step", "step"))
	o, err := Decode[UIOutline](ContractUIOutline, []byte(full))
	if err != nil {
		t.Fatalf("two failures and four states of the design: Decode() = %v", err)
	}
	states := o.Screens[0].States
	if len(states) != 6 || states[0].Kind != StateFailure || states[2].Kind != StateEmpty || states[3].Kind != StateError || states[4].Kind != StateStep || states[2].Requirement != "" {
		t.Errorf("states = %+v", states)
	}
	if !states[1].IsFailure() || states[2].IsFailure() {
		t.Errorf("IsFailure() = %v, %v, want true, false", states[1].IsFailure(), states[2].IsFailure())
	}
	if !slices.Equal(StateKinds(), []string{"failure", "empty", "error", "step"}) || MaxStates != 2 || MaxDesignStates != 4 {
		t.Errorf("StateKinds() = %v, MaxStates = %d, MaxDesignStates = %d", StateKinds(), MaxStates, MaxDesignStates)
	}
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(with(strings.Replace(state("none-yet", "empty"), `"name": "A state"`, `"name": "A state", "requirement": "An empty list says so."`, 1)))); err != nil {
		t.Errorf("an empty state that quotes the specification: Decode() = %v", err)
	}
	for name, c := range map[string]struct{ doc, want string }{
		"a failure with no requirement": {with(strings.Replace(failure, `, "requirement": "When the list cannot load, a notice says so."`, ``, 1)), "requirement"},
		"a third failure":               {with(failure, gone, strings.Replace(failure, "offline", "locked", 1)), "/screens/0/states: the screen home holds 3 failure states, at most 2"},
		"a fifth state of the design": {with(failure, state("a", "empty"), state("b", "error"), state("c", "step"), state("d", "step"), state("e", "step")),
			"/screens/0/states: the screen home holds 5 states of the kinds empty, error and step, at most 4"},
		"an unknown kind":              {with(state("loading", "loading")), "/screens/0/states/0/kind"},
		"no kind":                      {with(strings.Replace(failure, `"kind": "failure", `, ``, 1)), "kind"},
		"a seventh state":              {with(failure, gone, state("a", "empty"), state("b", "error"), state("c", "step"), state("d", "step"), state("e", "step")), "/screens/0/states"},
		"a state id twice among kinds": {with(failure, state("offline", "empty")), "the state offline of the screen home is used twice"},
	} {
		if c.doc == outlineDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UIOutline](ContractUIOutline, []byte(c.doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}

	// Check holds the rules for an outline that no JSON Schema read.
	o.Screens[0].States = []OutlineState{{ID: "a", Kind: "failure", Name: "A"}, {ID: "b", Kind: "loading", Name: "B"}, {ID: "c", Name: "C"}, {ID: "d", Kind: "step", Name: "D"}}
	err = o.Check()
	for _, want := range []string{
		"/screens/0/states/0/requirement: the failure state a has no requirement: quote the words of the specification that call for it",
		"/screens/0/states/1/kind: loading is not a kind of state: use one of failure, empty, error, step",
		"/screens/0/states/2/kind: the state c has no kind: use one of failure, empty, error, step",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Check() = %v, want %q", err, want)
		}
	}
	if err != nil && strings.Contains(err.Error(), "states/3") {
		t.Errorf("Check() = %v, and a step needs no requirement", err)
	}
}

// withNone returns the document with an empty list for the key.
func withNone(t *testing.T, doc, key string) string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(doc), &m); err != nil {
		t.Fatal(err)
	}
	if m[key] == nil {
		t.Fatalf("the document has no %s", key)
	}
	m[key] = json.RawMessage("[]")
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
