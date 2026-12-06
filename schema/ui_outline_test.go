package schema

import (
	"strings"
	"testing"
)

// outlineDoc is the outline of a small studio site: two screens, a flow to a screen the project already has, and two
// product components.
const outlineDoc = `{"title": "Example Studio", "slug": "example-studio", "summary": "A studio shows its galleries.",
"shell": "A top bar with the studio name and a navigation of two links, above the page; a footer with the contact line.",
"screens": [
  {"id": "home", "name": "Home", "address": "/", "purpose": "Lists the galleries.", "components": ["photo-grid"],
   "states": [{"id": "offline", "name": "Offline", "requirement": "When the list cannot load, a notice says so."}]},
  {"id": "viewer", "name": "Viewer", "address": "/galleries/summer-2026/photos/1", "purpose": "Shows one photo.", "components": ["photo-grid", "caption"]}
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
	if len(o.Screens) != 2 || o.Screens[0].States[0].Requirement == "" || o.Shell == "" || o.Components[1].Name != "caption" {
		t.Errorf("outline = %+v", o)
	}
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(`{"blocked": {"reason": "The spec names no screen."}}`)); err != nil {
		t.Errorf("a blocked outline is refused: %v", err)
	}
}

// The outline is checked before any later session runs, so what the join could not fix later is refused here.
func TestTheOutlineRefusesWhatTheJoinCouldNotFix(t *testing.T) {
	state := `{"id": "offline", "name": "Offline", "requirement": "When the list cannot load, a notice says so."}`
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
		"no shell":                      {`"shell": "A top bar with the studio name and a navigation of two links, above the page; a footer with the contact line.",`, ``, "shell"},
		"no screen":                     {`"flows"`, `"screens": [], "flows"`, "/screens"},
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
