package schema

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// protoCtx is what a design gives the check: the reference's classes, the parts of each recipe, the screen ids, the
// product components the screen lists, the steps data-gap takes and the button variant the company chose.
func protoCtx() PrototypeContext {
	return PrototypeContext{
		Classes:           []string{"ds-nav", "ds-image", "ds-icon", "ds-btn", "ds-link", "ds-card", "ds-page", "ds-stack", "ds-row", "ds-grid"},
		Parts:             map[string][]string{"photo-grid": {"root", "tile"}},
		Screens:           []string{"home", "viewer"},
		ProductComponents: []string{"photo-grid"},
		GapSteps:          []string{"1", "2", "3", "4", "5", "6", "7"},
		PrimaryButton:     "filled",
	}
}

// framed puts content in the one main of a prototype, which is its page frame.
func framed(content string) string { return `<main class="ds-page">` + content + `</main>` }

const protoHome = `<main class="ds-page"><img class="ds-image" src="logo/logo.svg" alt="Example Studio"/>
<section class="ds-stack" data-gap="4" data-component="photo-grid"><figure data-part="tile"><img class="ds-image" data-variant="rounded" src="placeholder.svg" alt="A sample photo"/></figure>
<svg class="ds-icon" data-variant="outline" viewBox="0 0 22 22" xmlns="http://www.w3.org/2000/svg"><path d="M2 2h18v18H2z"/></svg><br/>
<p>Fish &amp; chips &lt;b&gt;</p><div class="ds-row"><button class="ds-btn" data-variant="filled" type="button" disabled="disabled">Download</button><a class="ds-link" href="viewer.html">The viewer</a></div></section></main>`

func TestAGoodPrototypePasses(t *testing.T) {
	r := CheckPrototype(protoHome, protoCtx())
	if len(r.Problems) != 0 {
		t.Fatalf("Problems = %v", r.Problems)
	}
	for _, want := range []string{`<path d="M2 2h18v18H2z"></path>`, "<br>", "Fish &amp; chips &lt;b&gt;", `data-component="photo-grid"`} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("Body lacks %q:\n%s", want, r.Body)
		}
	}
	if strings.Contains(r.Body, "xmlns") || strings.Contains(r.Body, "</br>") {
		t.Errorf("Body holds XML that HTML does not read:\n%s", r.Body)
	}
	if !slices.Equal(r.Shown, []string{"photo-grid"}) {
		t.Errorf("Shown = %v", r.Shown)
	}
}

func TestAPrototypeThatLeavesTheDesignSystemIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"a script":                             {framed(`<script>alert(1)</script>`), "<script> is not an element a prototype may use"},
		"a style element":                      {framed(`<style>a{color:red}</style>`), "<style>"},
		"a stylesheet":                         {framed(`<link rel="stylesheet" href="x.css"/>`), "<link>"},
		"a style attribute":                    {framed(`<p style="color:red">x</p>`), "<p> may not have the attribute style"},
		"a handler":                            {framed(`<p onclick="alert(1)">x</p>`), "onclick"},
		"a link outside":                       {framed(`<a href="https://example.com/">x</a>`), "a link goes to a place on the page"},
		"a script link":                        {framed(`<a href="javascript:alert(1)">x</a>`), "href"},
		"a link to no screen":                  {framed(`<a href="checkout.html">x</a>`), "href"},
		"an image from outside":                {framed(`<img src="//example.com/a.png" alt="x"/>`), "a picture is one of logo/logo.svg, logo/mark.svg, placeholder.svg"},
		"a class of its own":                   {framed(`<p class="hero">x</p>`), "the class hero is not one of the reference's components.css"},
		"a component no recipe makes":          {framed(`<div data-component="lightbox"></div>`), "data-component lightbox is neither a base component nor a recipe of the design"},
		"a component the screen does not list": {framed(`<div data-component="other"></div>`), "data-component other"},
		"a part no recipe has":                 {framed(`<div data-component="photo-grid"><p data-part="caption"></p></div>`), "data-part caption is no part of the recipe of a component around it"},
		"markup that is not well formed":       {framed(`<p>one<br></p>`), "the markup is not well-formed XHTML"},
		"a body closed early":                  {`</body><body>` + framed(`<p>x</p>`), "well-formed"},
		"a declaration":                        {`<!DOCTYPE html>` + framed(`<p>x</p>`), "a prototype holds no declaration (<!...>)"},
		"a processing instruction":             {`<?x y?>` + framed(`<p>x</p>`), "a prototype holds no processing instruction (<?x)"},
		"an attribute given twice":             {framed(`<p id="a" id="b">x</p>`), "<p> gives the attribute id twice"},
		"a void element with content":          {framed(`<br><p>x</p></br>`), "<br> holds nothing"},
		"another namespace":                    {framed(`<x:div xmlns:x="urn:x">y</x:div>`), "<urn:x:div> is not an element a prototype may use"},
	} {
		r := CheckPrototype(c.body, protoCtx())
		if !slices.ContainsFunc(r.Problems, func(p string) bool { return strings.Contains(p, c.want) }) {
			t.Errorf("%s: Problems = %q, want one holding %q", name, r.Problems, c.want)
		}
		if slices.ContainsFunc(r.Problems, func(p string) bool { return strings.Contains(p, "<main>") }) {
			t.Errorf("%s: Problems = %q, and the markup is one main in the page frame", name, r.Problems)
		}
	}
}

// A component a recipe makes is shown only when the screen lists it.
func TestAProductComponentTheScreenDoesNotListIsRefused(t *testing.T) {
	ctx := protoCtx()
	ctx.ProductComponents = nil
	r := CheckPrototype(framed(`<div data-component="photo-grid"></div>`), ctx)
	want := "the page shows photo-grid, which the screen does not list in product_components"
	if !slices.Equal(r.Problems, []string{want}) {
		t.Errorf("Problems = %q, want %q", r.Problems, want)
	}
	if len(r.Shown) != 0 {
		t.Errorf("Shown = %v", r.Shown)
	}
}

func TestThePrototypeVocabularyIsExportedAsCopies(t *testing.T) {
	el := PrototypeElements()
	if !slices.Equal(el["a"], []string{"href"}) || !slices.Equal(el["img"], []string{"src", "alt", "width", "height"}) {
		t.Errorf("PrototypeElements() = a %v, img %v", el["a"], el["img"])
	}
	if _, ok := el["script"]; ok {
		t.Error("PrototypeElements() holds script")
	}
	el["a"][0], el["x"] = "changed", nil
	if again := PrototypeElements(); again["a"][0] != "href" || len(again["x"]) != 0 {
		t.Errorf("PrototypeElements() is the live map: %v", again["a"])
	}
	at := PrototypeAttributes()
	if !slices.Equal(at, []string{"class", "id", "role", "title", "tabindex", "lang", "hidden"}) {
		t.Errorf("PrototypeAttributes() = %v", at)
	}
	at[0] = "changed"
	if PrototypeAttributes()[0] != "class" {
		t.Error("PrototypeAttributes() is the live list")
	}
	im := PrototypeImages()
	if !slices.Equal(im, []string{"logo/logo.svg", "logo/mark.svg", "placeholder.svg"}) {
		t.Errorf("PrototypeImages() = %v", im)
	}
	im[0] = "changed"
	if PrototypeImages()[0] != "logo/logo.svg" {
		t.Error("PrototypeImages() is the live list")
	}
}

// problemsOf checks that a markup's problems are exactly want.
func problemsOf(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: Problems = %q, want %q", name, got, want)
	}
}

// A screen's prototype, and a state's, is one main element, and the content of main sits in one page frame: the class
// ds-page, on main itself or on the only element in main (delta §4.2). Odin writes the shell around it.
func TestAPrototypeIsOneMainInThePageFrame(t *testing.T) {
	for name, body := range map[string]string{
		"main is the page frame":                `<main class="ds-page"><h1>Galleries</h1><p>The newest first.</p></main>`,
		"the frame is the only element in main": "<main>\n  <div class=\"ds-page\"><h1>Galleries</h1></div>\n</main>",
		"a narrow page of fields":               `<main class="ds-page" data-width="narrow"><h1>Log in</h1></main>`,
		"a narrow frame in main":                `<main><div class="ds-page ds-stack" data-width="narrow" data-gap="4"><h1>Log in</h1></div></main>`,
		"a frame that is a stack":               `<main class="ds-page ds-stack" data-gap="5"><h1>Galleries</h1></main>`,
		"space and a comment around main":       "\n<!-- the home screen -->\n<main class=\"ds-page\"><h1>Galleries</h1></main>\n",
		"main with no content":                  `<main class="ds-page"/>`,
	} {
		r := CheckPrototype(body, protoCtx())
		problemsOf(t, name, r.Problems)
		if !strings.HasPrefix(strings.TrimSpace(r.Body), "<main") || !strings.HasSuffix(strings.TrimSpace(r.Body), "</main>") {
			t.Errorf("%s: Body = %q, want the one main", name, r.Body)
		}
	}

	oneMain := func(root string) string {
		return "a prototype is one <main> element, and this one holds " + root + " at its root: Odin writes the shell, the header before <main> and the footer after it, so a prototype holds only <main>"
	}
	const frame = "the content of <main> sits in one page frame, the class ds-page on <main> itself or on the only element in <main>, and nothing is outside it"
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"a header before main":           {`<header><h1>Example Studio</h1></header><main class="ds-page"><p>x</p></main>`, []string{oneMain("<header>, <main>")}},
		"a footer after main":            {`<main class="ds-page"><p>x</p></main><footer><p>Example Studio</p></footer>`, []string{oneMain("<main>, <footer>")}},
		"a nav element before main":      {`<nav><a href="viewer.html">Viewer</a></nav><main class="ds-page"><p>x</p></main>`, []string{oneMain("<nav>, <main>")}},
		"a page frame that is not main":  {`<div class="ds-page"><p>x</p></div>`, []string{oneMain("<div>")}},
		"a section, not main":            {`<section class="ds-page"><p>x</p></section>`, []string{oneMain("<section>")}},
		"two mains":                      {`<main class="ds-page"><p>x</p></main><main><p>y</p></main>`, []string{oneMain("<main>, <main>")}},
		"text beside main":               {`Galleries <main class="ds-page"><p>x</p></main>`, []string{oneMain("<main> and text")}},
		"text and no element":            {`Galleries`, []string{oneMain("text"), "no element has the class ds-page: " + frame}},
		"nothing":                        {``, []string{oneMain("nothing"), "no element has the class ds-page: " + frame}},
		"a comment and nothing else":     {`<!-- later -->`, []string{oneMain("nothing"), "no element has the class ds-page: " + frame}},
		"a paragraph, not main":          {`<p>x</p>`, []string{oneMain("<p>"), "no element has the class ds-page: " + frame}},
		"a main in main":                 {`<main class="ds-page"><main><p>x</p></main></main>`, []string{"<main> is inside <main>: a prototype is one <main> element"}},
		"no page frame":                  {`<main><h1>Galleries</h1><p>x</p></main>`, []string{"no element has the class ds-page: " + frame}},
		"two page frames":                {`<main class="ds-page"><div class="ds-page"><p>x</p></div></main>`, []string{"2 elements have the class ds-page: " + frame}},
		"two page frames in main":        {`<main><div class="ds-page"><p>x</p></div><div class="ds-page"><p>y</p></div></main>`, []string{"2 elements have the class ds-page: " + frame}},
		"an element beside the frame":    {`<main><div class="ds-page"><p>x</p></div><p>Outside.</p></main>`, []string{"<main> holds something beside the element with the class ds-page: " + frame}},
		"an element before the frame":    {`<main><h1>Galleries</h1><div class="ds-page"><p>x</p></div></main>`, []string{"<main> holds something beside the element with the class ds-page: " + frame}},
		"text beside the frame":          {`<main>Galleries <div class="ds-page"><p>x</p></div></main>`, []string{"<main> holds something beside the element with the class ds-page: " + frame}},
		"a frame deeper in main":         {`<main><section><div class="ds-page"><p>x</p></div></section></main>`, []string{"the class ds-page is on a <div> that is not a child of <main>: " + frame}},
		"data-width on another element":  {`<main class="ds-page"><div data-width="narrow"><p>x</p></div></main>`, []string{"<div> may not have data-width: only the page frame, the element with the class ds-page, takes it"}},
		"data-width on a stack":          {`<main class="ds-page"><div class="ds-stack" data-width="narrow"><p>x</p></div></main>`, []string{"<div> may not have data-width: only the page frame, the element with the class ds-page, takes it"}},
		"a width that is not narrow":     {`<main class="ds-page" data-width="wide"><p>x</p></main>`, []string{`data-width "wide": the page frame takes data-width="narrow", for a page of fields, or no data-width`}},
		"an empty width":                 {`<main class="ds-page" data-width=""><p>x</p></main>`, []string{`data-width "": the page frame takes data-width="narrow", for a page of fields, or no data-width`}},
		"markup that is not well formed": {`<main class="ds-page"><p>one<br></p></main>`, []string{"the markup is not well-formed XHTML (XML syntax error on line 1: element <br> closed by </p>): close every element, as <br/> and <img ... />, and quote every attribute"}},
	} {
		problemsOf(t, name, CheckPrototype(c.body, protoCtx()).Problems, c.want...)
	}
}

// The navigation belongs to a shell, which Odin writes around main: a screen's prototype does not hold it (delta
// §4.2). A nav element of the content, as the pages of a list, is not the navigation.
func TestTheNavigationIsRefusedInAScreen(t *testing.T) {
	const tail = ": the navigation belongs to a shell, which Odin writes around <main>, so a screen's prototype does not hold it"
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"the class of the navigation":   {framed(`<nav class="ds-nav" data-variant="left"><a href="viewer.html">Viewer</a></nav><p>x</p>`), []string{"<nav> is the navigation (the class ds-nav)" + tail}},
		"the navigation as a component": {framed(`<div data-component="navigation"><a href="viewer.html">Viewer</a></div>`), []string{`<div> is the navigation (data-component="navigation")` + tail}},
		"both on one element":           {framed(`<nav class="ds-nav" data-component="navigation"><a href="viewer.html">Viewer</a></nav>`), []string{"<nav> is the navigation (the class ds-nav)" + tail}},
		"the navigation before main": {`<nav class="ds-nav"><a href="viewer.html">Viewer</a></nav>` + framed(`<p>x</p>`), []string{"<nav> is the navigation (the class ds-nav)" + tail,
			"a prototype is one <main> element, and this one holds <nav>, <main> at its root: Odin writes the shell, the header before <main> and the footer after it, so a prototype holds only <main>"}},
		"a nav element of the content": {framed(`<nav aria-label="Pages"><a href="#older">Older</a></nav>`), nil},
	} {
		problemsOf(t, name, CheckPrototype(c.body, protoCtx()).Problems, c.want...)
	}
}

// data-gap sets the gap of a stack, a row or a grid to a step of the company's spacing scale (brand tools spec §5.5).
// The steps are the ones the design input's stylesheet names; a check with none does not read the value.
func TestDataGapIsAStepOfAStackARowOrAGrid(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"a stack":             {framed(`<div class="ds-stack" data-gap="1"><p>x</p></div>`), nil},
		"a row":               {framed(`<div class="ds-row" data-gap="7"><p>x</p></div>`), nil},
		"a grid":              {framed(`<ul class="ds-grid" data-gap="3"><li>x</li></ul>`), nil},
		"a card that stacks":  {framed(`<div class="ds-card ds-stack" data-gap="2"><p>x</p></div>`), nil},
		"no gap":              {framed(`<div class="ds-stack"><p>x</p></div>`), nil},
		"an element no class": {framed(`<div data-gap="3"><p>x</p></div>`), []string{"<div> may not have data-gap: only an element with the class ds-stack, ds-row or ds-grid takes it"}},
		"a card":              {framed(`<section class="ds-card" data-gap="3"><p>x</p></section>`), []string{"<section> may not have data-gap: only an element with the class ds-stack, ds-row or ds-grid takes it"}},
		"the page frame":      {`<main class="ds-page" data-gap="3"><p>x</p></main>`, []string{"<main> may not have data-gap: only an element with the class ds-stack, ds-row or ds-grid takes it"}},
		"a step too far":      {framed(`<div class="ds-stack" data-gap="8"><p>x</p></div>`), []string{`data-gap "8" is not a step of the spacing scale: use one of 1, 2, 3, 4, 5, 6, 7`}},
		"a word":              {framed(`<div class="ds-row" data-gap="large"><p>x</p></div>`), []string{`data-gap "large" is not a step of the spacing scale: use one of 1, 2, 3, 4, 5, 6, 7`}},
		"a token":             {framed(`<div class="ds-grid" data-gap="--space-3"><p>x</p></div>`), []string{`data-gap "--space-3" is not a step of the spacing scale: use one of 1, 2, 3, 4, 5, 6, 7`}},
		"an empty gap":        {framed(`<div class="ds-grid" data-gap=""><p>x</p></div>`), []string{`data-gap "" is not a step of the spacing scale: use one of 1, 2, 3, 4, 5, 6, 7`}},
	} {
		problemsOf(t, name, CheckPrototype(c.body, protoCtx()).Problems, c.want...)
	}

	// A company with an eighth step: the steps are the context's, not a list of the check.
	ctx := protoCtx()
	ctx.GapSteps = []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	problemsOf(t, "an eighth step", CheckPrototype(framed(`<div class="ds-stack" data-gap="8"><p>x</p></div>`), ctx).Problems)

	// With no steps, the value is not read; where data-gap may be is still checked.
	ctx.GapSteps = nil
	problemsOf(t, "no steps, any value", CheckPrototype(framed(`<div class="ds-stack" data-gap="12"><p>x</p></div>`), ctx).Problems)
	problemsOf(t, "no steps, no layout class", CheckPrototype(framed(`<div data-gap="2"><p>x</p></div>`), ctx).Problems,
		"<div> may not have data-gap: only an element with the class ds-stack, ds-row or ds-grid takes it")
}

// The steps are read from the stylesheet's text: one rule for each step of the company's scale, and no other list.
func TestTheGapStepsAreReadFromTheStylesheet(t *testing.T) {
	css := `.ds-stack { display: grid; gap: var(--space-3); }
/* data-gap chooses the gap. */
:is(.ds-stack, .ds-row, .ds-grid)[data-gap="1"] { gap: var(--space-1); }
:is(.ds-stack, .ds-row, .ds-grid)[data-gap="2"] { gap: var(--space-2); }
:is(.ds-stack, .ds-row, .ds-grid)[data-gap="3"] { gap: var(--space-3); }
:is(.ds-stack, .ds-row, .ds-grid)[data-gap="10"] { gap: var(--space-10); }
.ds-page[data-width="narrow"] { max-width: 30rem; }
.ds-row[data-gap="2"] > a { min-height: var(--target); }
.ds-btn[data-variant="filled"] { color: var(--color-on-accent); }`
	if got := GapSteps(css); !slices.Equal(got, []string{"1", "2", "3", "10"}) {
		t.Errorf("GapSteps() = %q, want each step once, in the stylesheet's order", got)
	}
	for name, css := range map[string]string{
		"an empty stylesheet":           ``,
		"a stylesheet with no data-gap": `.ds-btn { color: var(--color-accent-text); }`,
		"a gap that is no number":       `.ds-stack[data-gap="wide"] { gap: 4rem; }`,
	} {
		if got := GapSteps(css); len(got) != 0 {
			t.Errorf("%s: GapSteps() = %q, want none", name, got)
		}
	}
}

// A prototype names a logo or a mark by its file of light mode, and Odin's page shows the file of the mode (delta
// §4.2). The file of dark mode is the light file's name with -dark before .svg (brand tools spec).
func TestALogoIsNamedByItsLightFile(t *testing.T) {
	for _, src := range []string{"logo/logo.svg", "logo/mark.svg", "placeholder.svg"} {
		img := `<img class="ds-image" src="` + src + `" alt="Example Studio"/>`
		problemsOf(t, src+" in a prototype", CheckPrototype(framed(img), protoCtx()).Problems)
		problemsOf(t, src+" in a shell", CheckShell(`<header>`+img+`</header>`, protoCtx()).Problems)
	}
	for src, light := range map[string]string{"logo/logo-dark.svg": "logo/logo.svg", "logo/mark-dark.svg": "logo/mark.svg"} {
		img := `<img class="ds-image" src="` + src + `" alt="Example Studio"/>`
		want := `src "` + src + `": name the file of light mode, ` + light + `: Odin shows the file of the mode on the page`
		problemsOf(t, src+" in a prototype", CheckPrototype(framed(img), protoCtx()).Problems, want)
		problemsOf(t, src+" in a shell", CheckShell(`<header>`+img+`</header>`, protoCtx()).Problems, want)
	}
	problemsOf(t, "a dark file of no logo", CheckPrototype(framed(`<img src="placeholder-dark.svg" alt="x"/>`), protoCtx()).Problems,
		`src "placeholder-dark.svg": a picture is one of logo/logo.svg, logo/mark.svg, placeholder.svg`)

	if im := PrototypeImages(); !slices.Equal(im, []string{"logo/logo.svg", "logo/mark.svg", "placeholder.svg"}) {
		t.Errorf("PrototypeImages() = %v, want the files of light mode only", im)
	}
	for src, want := range map[string]string{"logo/logo.svg": "logo/logo-dark.svg", "logo/mark.svg": "logo/mark-dark.svg",
		"placeholder.svg": "", "logo/logo-dark.svg": "", "hero.svg": "", "": ""} {
		if got := DarkImage(src); got != want {
			t.Errorf("DarkImage(%q) = %q, want %q", src, got, want)
		}
	}
}

// The reference stylesheet of a design input holds the four layout classes (brand tools spec §5.5). The design
// input's check, which is Odin's, refuses one that lacks any, with a reason that says to regenerate the reference.
func TestADesignInputWithoutLayoutIsRefused(t *testing.T) {
	if got := LayoutClasses(); !slices.Equal(got, []string{"ds-page", "ds-stack", "ds-row", "ds-grid"}) {
		t.Errorf("LayoutClasses() = %v", got)
	}
	LayoutClasses()[0] = "changed"
	if LayoutClasses()[0] != "ds-page" {
		t.Error("LayoutClasses() is the live list")
	}
	whole := []string{"ds-btn", "ds-grid", "ds-row", "ds-stack", "ds-page", "ds-nav"}
	if got := MissingLayoutClasses(whole); len(got) != 0 {
		t.Errorf("MissingLayoutClasses(the whole list) = %v", got)
	}
	if got := LayoutRefusal(whole); got != "" {
		t.Errorf("LayoutRefusal(the whole list) = %q", got)
	}
	for name, c := range map[string]struct {
		classes []string
		lacks   []string
		want    string
	}{
		"a reference made before the layout classes": {[]string{"ds-btn", "ds-nav", "ds-card"}, []string{"ds-page", "ds-stack", "ds-row", "ds-grid"},
			"the reference's components.css has no ds-page, ds-stack, ds-row, ds-grid: a design input holds the layout classes ds-page, ds-stack, ds-row, ds-grid, so regenerate its reference"},
		"no page frame": {[]string{"ds-btn", "ds-stack", "ds-row", "ds-grid"}, []string{"ds-page"},
			"the reference's components.css has no ds-page: a design input holds the layout classes ds-page, ds-stack, ds-row, ds-grid, so regenerate its reference"},
		"no row and no grid": {[]string{"ds-page", "ds-stack"}, []string{"ds-row", "ds-grid"},
			"the reference's components.css has no ds-row, ds-grid: a design input holds the layout classes ds-page, ds-stack, ds-row, ds-grid, so regenerate its reference"},
		"no class at all": {nil, []string{"ds-page", "ds-stack", "ds-row", "ds-grid"},
			"the reference's components.css has no ds-page, ds-stack, ds-row, ds-grid: a design input holds the layout classes ds-page, ds-stack, ds-row, ds-grid, so regenerate its reference"},
	} {
		if got := MissingLayoutClasses(c.classes); !slices.Equal(got, c.lacks) {
			t.Errorf("%s: MissingLayoutClasses() = %v, want %v", name, got, c.lacks)
		}
		if got := LayoutRefusal(c.classes); got != c.want {
			t.Errorf("%s: LayoutRefusal() = %q, want %q", name, got, c.want)
		}
	}
}

// A shell is what Odin writes around main: it holds the navigation and no main, and it is in no page frame. The rules
// of data-gap and of the logo hold in it as in a prototype.
func TestAShellHoldsTheNavigationAndNoMain(t *testing.T) {
	ctx := protoCtx()
	for name, markup := range map[string]string{
		"a header with the navigation": `<header><nav class="ds-nav" data-component="navigation" data-variant="left"><img class="ds-image" src="logo/mark.svg" alt="Example Studio"/><span class="ds-row" data-gap="2"><a href="home.html">Galleries</a><a href="viewer.html">Viewer</a></span></nav></header>`,
		"a navigation with no header":  `<nav class="ds-nav"><a href="home.html">Galleries</a></nav>`,
		"two elements at the root":     `<p>Example Studio</p><nav class="ds-nav"><a href="home.html">Galleries</a></nav>`,
		"a footer in no page frame":    `<footer><p>Write to Example Studio.</p></footer>`,
		"text and no element":          `Example Studio`,
	} {
		problemsOf(t, name, CheckShell(markup, ctx).Problems)
	}
	const noMain = "<main> is not an element of a shell: Odin writes the header before the <main> of a screen and the footer after it"
	for name, c := range map[string]struct {
		markup string
		want   []string
	}{
		"a main":                         {`<main class="ds-page"><p>x</p></main>`, []string{noMain}},
		"a main in a header":             {`<header><main><p>x</p></main></header>`, []string{noMain}},
		"a gap on no layout class":       {`<nav class="ds-nav" data-gap="2"><a href="home.html">Galleries</a></nav>`, []string{"<nav> may not have data-gap: only an element with the class ds-stack, ds-row or ds-grid takes it"}},
		"a gap that is no step":          {`<nav class="ds-nav"><span class="ds-row" data-gap="9"><a href="home.html">Galleries</a></span></nav>`, []string{`data-gap "9" is not a step of the spacing scale: use one of 1, 2, 3, 4, 5, 6, 7`}},
		"a logo by its dark file":        {`<nav class="ds-nav"><img src="logo/logo-dark.svg" alt="Example Studio"/></nav>`, []string{`src "logo/logo-dark.svg": name the file of light mode, logo/logo.svg: Odin shows the file of the mode on the page`}},
		"a product component, as before": {`<nav data-component="photo-grid">x</nav>`, []string{"data-component photo-grid is not a base component: a shell is around every screen that names it, so it shows base components only"}},
	} {
		problemsOf(t, name, CheckShell(c.markup, ctx).Problems, c.want...)
	}

	// An outline is read with no design input: it knows no class and no step, and holds the same rules.
	for name, c := range map[string]struct{ header, want string }{
		"a main":                   {`<main><p>x</p></main>`, "/shells/0/header: " + noMain},
		"a gap on no layout class": {`<nav class=\"ds-nav\" data-gap=\"2\">x</nav>`, "/shells/0/header: <nav> may not have data-gap: only an element with the class ds-stack, ds-row or ds-grid takes it"},
		"a logo by its dark file":  {`<nav><img src=\"logo/mark-dark.svg\" alt=\"Example Studio\"/></nav>`, "/shells/0/header: src \"logo/mark-dark.svg\": name the file of light mode, logo/mark.svg: Odin shows the file of the mode on the page"},
	} {
		doc := strings.Replace(outlineDoc, outlineHeader, c.header, 1)
		if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
	for name, header := range map[string]string{
		"a gap of any value on a row": `<nav class=\"ds-nav\"><span class=\"ds-row\" data-gap=\"12\"><a href=\"home.html\">Galleries</a></span></nav>`,
		"the mark":                    `<nav class=\"ds-nav\"><img src=\"logo/mark.svg\" alt=\"Example Studio\"/></nav>`,
	} {
		doc := strings.Replace(outlineDoc, outlineHeader, header, 1)
		if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err != nil {
			t.Errorf("%s: Decode() = %v", name, err)
		}
	}
}

// words returns n words.
func words(n int) string { return strings.TrimSuffix(strings.Repeat("word ", n), " ") }

// notWellFormed is the one reason for markup that ends in <p>one<br></p>, on one line.
const notWellFormed = "the markup is not well-formed XHTML (XML syntax error on line 1: element <br> closed by </p>): close every element, as <br/> and <img ... />, and quote every attribute"

// A paragraph holds at most MaxParagraphWords words, and a prototype at most MaxPrototypeWords, with everything in
// main counted (delta §4.2, the measured check). A word is a run of characters that are no space. A shell keeps the
// rule of the paragraph and has no budget of its own.
func TestThePrototypeKeepsToItsWordBudget(t *testing.T) {
	if MaxParagraphWords != 30 || MaxPrototypeWords != 90 {
		t.Errorf("the budgets are %d and %d words, want 30 and 90", MaxParagraphWords, MaxPrototypeWords)
	}
	paragraph := func(starts string, n int) string {
		return fmt.Sprintf("the paragraph that starts %q has %d words, and a paragraph holds at most 30: say it in fewer words", starts, n)
	}
	prototype := func(n int) string {
		return fmt.Sprintf("the prototype has %d words, and a prototype holds at most 90, with its headings, its labels and its buttons counted: show less, and say it in fewer words", n)
	}
	const lead = "Example Studio keeps every gallery safe" // 6 words
	// full holds 90 words: 5 in headings, 58 in paragraphs, 3 in a label, 3 in a button, 6 in a list, 6 in a table,
	// 4 in small print, and 5 in the last paragraph.
	const table = `<table><thead><tr><th>Gallery</th><th>Photos</th></tr></thead><tbody><tr><td>Summer 2026</td><td>48 photos</td></tr></tbody></table>`
	full := `<h1>Your galleries</h1><p>` + words(30) + `</p><section><h2>Share a gallery</h2><p>` + words(28) + `</p>` +
		`<label for="who">Who gets it</label><input id="who" name="who" type="text"/>` +
		`<button class="ds-btn" data-variant="filled" type="button">Send the link</button></section>` +
		`<ul><li>Summer 2026</li><li>A wedding in May</li></ul>` + table +
		`<small>Made by Example Studio.</small><p>` + words(5) + `</p>`
	one := `<button class="ds-btn" data-variant="outlined" type="button">More</button>`

	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"a paragraph of 30 words": {framed(`<p>` + words(30) + `</p>`), nil},
		"a prototype of 90 words": {framed(full), nil},
		"options are not counted": {framed(full + `<select name="sort"><option value="new">The newest ones first</option><option value="old">The oldest ones first</option></select>`), nil},
		"attributes are not counted": {framed(full + `<input name="q" type="text" placeholder="Search every gallery by its name" title="Type a name" aria-label="Search the galleries"/>` +
			`<img class="ds-image" src="placeholder.svg" alt="A sample photo of a wedding"/>`), nil},
		"a comment is not counted":             {framed(`<p>` + words(30) + `<!-- ` + words(5) + ` --></p>`), nil},
		"white space of any kind":              {framed("<p>\n\t" + strings.Repeat("word\n\t  ", 30) + "</p>"), nil},
		"a word in two pieces, in a paragraph": {framed(`<p>` + words(29) + ` Exam<em>ple</em></p>`), nil},

		"a paragraph of 31 words":                 {framed(`<p>` + lead + ` ` + words(25) + `</p>`), []string{paragraph(lead, 31)}},
		"words in the elements of a paragraph":    {framed(`<p>` + lead + ` <a href="#more">two more</a> ` + words(22) + ` <strong>last</strong></p>`), []string{paragraph(lead, 31)}},
		"a line break parts two words":            {framed(`<p>` + lead + ` ` + words(24) + `<br/>more</p>`), []string{paragraph(lead, 31)}},
		"a space that does not break parts words": {framed(`<p>` + lead + ` ` + words(23) + ` one&#160;two</p>`), []string{paragraph(lead, 31)}},
		"a paragraph deep in the page":            {framed(`<section><div class="ds-stack"><p>` + lead + ` ` + words(25) + `</p></div></section>`), []string{paragraph(lead, 31)}},
		"two long paragraphs": {framed(`<p>` + lead + ` ` + words(25) + `</p><p>A second one that says too much ` + words(30) + `</p>`),
			[]string{paragraph(lead, 31), paragraph("A second one that says too", 37)}},
		"a paragraph in a paragraph": {framed(`<p>` + words(2) + `<p>` + lead + ` ` + words(25) + `</p></p>`), []string{paragraph(lead, 31)}},
		"a prototype of 91 words":    {framed(full + one), []string{prototype(91)}},
		"a long paragraph in a long prototype": {framed(`<p>` + lead + ` ` + words(25) + `</p><p>` + words(30) + `</p><p>` + words(30) + `</p>`),
			[]string{paragraph(lead, 31), prototype(91)}},
		"a word in two pieces, in the prototype": {framed(`<ul>` + strings.Repeat(`<li>word</li>`, 89) + `<li>Exam<em>ple</em></li></ul>`), []string{prototype(91)}},
		"markup that is not well formed":         {framed(`<p>` + lead + ` ` + words(95) + `</p><p>one<br></p>`), []string{notWellFormed}},
	} {
		problemsOf(t, name, CheckPrototype(c.body, protoCtx()).Problems, c.want...)
	}

	// A screen's prototype and each state's are counted alone: each is one call.
	sixty := framed(`<p>` + words(30) + `</p><p>` + words(30) + `</p>`)
	problemsOf(t, "a screen of 60 words", CheckPrototype(sixty, protoCtx()).Problems)
	problemsOf(t, "its state of 60 words", CheckPrototype(sixty, protoCtx()).Problems)

	// A shell keeps the rule of the paragraph and has no budget of its own.
	problemsOf(t, "a shell with a long paragraph", CheckShell(`<footer><p>`+lead+` `+words(25)+`</p></footer>`, protoCtx()).Problems, paragraph(lead, 31))
	problemsOf(t, "a shell of 120 words", CheckShell(`<footer><ul>`+strings.Repeat(`<li>word</li>`, 120)+`</ul></footer>`, protoCtx()).Problems)
	doc := strings.Replace(outlineDoc, outlineHeader, `<header><p>`+lead+` `+words(25)+`</p></header>`, 1)
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err == nil || !strings.Contains(err.Error(), "/shells/0/header: "+paragraph(lead, 31)) {
		t.Errorf("an outline with a long paragraph in a shell: Decode() = %v, want the reason of the paragraph", err)
	}
}

// A section holds at most one button of the variant the company chose, its primary button, and so do the buttons in
// no section, taken together (delta §4.2, the measured check). A button is a button element or a link with the class
// ds-btn. The secondary button is outlined whatever the primary variant (brand tools spec §5.5), so a company whose
// button is outlined is not checked.
func TestOneFilledButtonInASection(t *testing.T) {
	btn := func(variant, says string) string {
		return `<button class="ds-btn" data-variant="` + variant + `" type="button">` + says + `</button>`
	}
	many := func(where string, n int, variant, buttons string) string {
		return fmt.Sprintf(`%s holds %d %s buttons (%s), and it holds at most one, the button of its main action: the secondary button is outlined, so give the others data-variant="outlined"`, where, n, variant, buttons)
	}
	row := func(content string) string { return `<div class="ds-row">` + content + `</div>` }
	const icon = `<svg class="ds-icon" data-variant="filled" viewBox="0 0 22 22"><path d="M2 2h18v18H2z"/></svg>`
	const share = `the section "Share a gallery"`
	two := btn("filled", "Send the link") + btn("filled", "Copy the link")
	const sendCopy = `"Send the link", "Copy the link"`

	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"a filled and an outlined button":     {framed(`<section><h2>Share a gallery</h2>` + row(btn("filled", "Send the link")+btn("outlined", "Cancel")) + `</section>`), nil},
		"one in each section":                 {framed(`<section><h2>Share a gallery</h2>` + btn("filled", "Send the link") + `</section><section><h2>Delete it</h2>` + btn("filled", "Delete") + `</section>`), nil},
		"one in a section and one outside":    {framed(btn("filled", "New gallery") + `<section><h2>Share a gallery</h2>` + btn("filled", "Send the link") + `</section>`), nil},
		"one in a section and one inside it":  {framed(`<section><h2>Share a gallery</h2>` + btn("filled", "Send the link") + `<section><h3>Or print it</h3>` + btn("filled", "Print") + `</section></section>`), nil},
		"a link drawn as an outlined button":  {framed(`<section>` + row(btn("filled", "Send the link")+`<a class="ds-btn" data-variant="outlined" href="viewer.html">Open the viewer</a>`) + `</section>`), nil},
		"two soft buttons":                    {framed(`<section>` + row(btn("soft", "Sort")+btn("soft", "Filter")) + `</section>`), nil},
		"filled icons beside a filled button": {framed(`<section>` + icon + icon + btn("filled", "Send the link") + `</section>`), nil},

		"two in one section":   {framed(`<section><h2>Share a gallery</h2>` + row(two) + `</section>`), []string{many(share, 2, "filled", sendCopy)}},
		"three in one section": {framed(`<section><h2>Share a gallery</h2>` + row(two+btn("filled", "Print")) + `</section>`), []string{many(share, 3, "filled", sendCopy+`, "Print"`)}},
		"a button and a link drawn as one": {framed(`<section><h2>Share a gallery</h2>` + row(btn("filled", "Send the link")+`<a class="ds-btn" data-variant="filled" href="viewer.html">Open the viewer</a>`) + `</section>`),
			[]string{many(share, 2, "filled", `"Send the link", "Open the viewer"`)}},
		"a section with no heading":  {framed(`<section>` + row(two) + `</section>`), []string{many("a section with no heading", 2, "filled", sendCopy)}},
		"outside any section":        {framed(`<h1>Your galleries</h1>` + row(two)), []string{many("the markup outside any section", 2, "filled", sendCopy)}},
		"apart, outside any section": {framed(btn("filled", "Send the link") + `<section>` + btn("filled", "Print") + `</section><div>` + btn("filled", "Copy the link") + `</div>`), []string{many("the markup outside any section", 2, "filled", sendCopy)}},
		"two in the section inside": {framed(`<section><h2>Share a gallery</h2>` + btn("filled", "Print") + `<section><h3>Or send it</h3>` + row(two) + `</section></section>`),
			[]string{many(`the section "Or send it"`, 2, "filled", sendCopy)}},
		"two sections, and outside": {framed(row(two) + `<section><h2>Share a gallery</h2>` + row(two) + `</section><section><h2>Delete it</h2>` + row(two) + `</section>`),
			[]string{many(share, 2, "filled", sendCopy), many(`the section "Delete it"`, 2, "filled", sendCopy), many("the markup outside any section", 2, "filled", sendCopy)}},
		"the heading after the buttons": {framed(`<section>` + row(two) + `<h2>Share a gallery</h2></section>`), []string{many(share, 2, "filled", sendCopy)}},
		"a long heading": {framed(`<section><h2>Everything you can do with a gallery today</h2>` + row(two) + `</section>`),
			[]string{many(`the section "Everything you can do with a"`, 2, "filled", sendCopy)}},
		"buttons with no words": {framed(`<section><h2>Share a gallery</h2>` + row(`<button class="ds-btn" data-variant="filled" type="button" aria-label="Close the notice">`+icon+`</button><button class="ds-btn" data-variant="filled" type="button"></button>`) + `</section>`),
			[]string{many(share, 2, "filled", `"Close the notice", one with no words`)}},
		"markup that is not well formed": {framed(`<section><h2>Share a gallery</h2>` + row(two) + `</section><p>one<br></p>`), []string{notWellFormed}},
	} {
		problemsOf(t, name, CheckPrototype(c.body, protoCtx()).Problems, c.want...)
	}

	// The variant is the company's: a company whose button is soft has one soft button in a section.
	ctx := protoCtx()
	ctx.PrimaryButton = "soft"
	problemsOf(t, "soft: two soft buttons", CheckPrototype(framed(`<section><h2>Share a gallery</h2>`+row(btn("soft", "Send the link")+btn("soft", "Copy the link"))+`</section>`), ctx).Problems,
		many(share, 2, "soft", sendCopy))
	problemsOf(t, "soft: two filled buttons", CheckPrototype(framed(`<section>`+row(two)+`</section>`), ctx).Problems)

	// A company whose button is outlined: its primary and its secondary button are the same variant, so they are not
	// counted. With no variant in the context, the buttons are not counted either.
	ctx.PrimaryButton = "outlined"
	problemsOf(t, "outlined: three outlined buttons", CheckPrototype(framed(`<section>`+row(btn("outlined", "Send")+btn("outlined", "Copy")+btn("outlined", "Print"))+`</section>`), ctx).Problems)
	ctx.PrimaryButton = ""
	problemsOf(t, "no variant: two filled buttons", CheckPrototype(framed(`<section>`+row(two)+`</section>`), ctx).Problems)

	// The rule holds in a shell, where the header and the footer are each read alone. An outline is read with no
	// design input, so it does not know the company's button.
	problemsOf(t, "a shell with two", CheckShell(`<header class="ds-row">`+two+`</header>`, protoCtx()).Problems, many("the markup outside any section", 2, "filled", sendCopy))
	problemsOf(t, "a shell with one", CheckShell(`<header class="ds-row">`+btn("filled", "Book a day")+btn("outlined", "Log in")+`</header>`, protoCtx()).Problems)
	doc := strings.Replace(outlineDoc, outlineHeader, strings.ReplaceAll(`<header class="ds-row">`+two+`</header>`, `"`, `\"`), 1)
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err != nil {
		t.Errorf("an outline with two filled buttons in a shell: Decode() = %v, want it read", err)
	}
}

// A link and a button that follow each other, with nothing but white space between them, stand in an element with the
// class ds-row or ds-stack, which sets the space between them (delta §4.2, the measured check). A link in a sentence
// is not this case. In a shell the navigation is a row of its own.
func TestALinkBesideAButtonSitsInARowOrAStack(t *testing.T) {
	const (
		link     = `<a class="ds-link" href="viewer.html">Forgot your password?</a>`
		button   = `<button class="ds-btn" data-variant="filled" type="submit">Log in</button>`
		cancel   = `<button class="ds-btn" data-variant="outlined" type="button">Cancel</button>`
		join     = `<a class="ds-link" href="#join">Join</a>`
		theLink  = `the link "Forgot your password?"`
		theLogIn = `the button "Log in"`
		icon     = `<svg class="ds-icon" viewBox="0 0 22 22"><path d="M2 2h18v18H2z"/></svg>`
	)
	in := func(name string) string { return "in a <" + name + "> that is neither a row nor a stack" }
	beside := func(first, second, where string) string {
		return first + " and " + second + " follow each other " + where + ": put them in an element with the class ds-row or ds-stack, which sets the space between them"
	}

	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"in a row":                        {framed(`<div class="ds-row">` + link + button + `</div>`), nil},
		"in a stack":                      {framed(`<div class="ds-stack" data-gap="2">` + button + link + `</div>`), nil},
		"in a card that is a stack":       {framed(`<div class="ds-card ds-stack">` + button + link + `</div>`), nil},
		"in a page frame that is a stack": {`<main class="ds-page ds-stack">` + button + link + `</main>`, nil},
		"a link in a sentence":            {framed(`<p>No account yet? ` + join + ` ` + button + `</p>`), nil},
		"words between them":              {framed(`<div>` + link + ` or ` + button + `</div>`), nil},
		"words after them":                {framed(`<p>` + join + ` ` + button + ` to see your galleries.</p>`), nil},
		"an element between them":         {framed(`<div>` + link + `<br/>` + button + `</div>`), nil},
		"two links":                       {framed(`<div>` + link + join + `</div>`), nil},
		"two buttons":                     {framed(`<div>` + button + cancel + `</div>`), nil},
		"a link drawn as a button":        {framed(`<div><a class="ds-btn" data-variant="outlined" href="viewer.html">Open the viewer</a>` + button + `</div>`), nil},
		"each in its own element":         {framed(`<div><div>` + link + `</div><div>` + button + `</div></div>`), nil},

		"a link then a button":                {framed(`<div>` + link + button + `</div>`), []string{beside(theLink, theLogIn, in("div"))}},
		"a button then a link, on two lines":  {framed("<section>\n  " + button + "\n  <!-- or -->\n  " + link + "\n</section>"), []string{beside(theLogIn, theLink, in("section"))}},
		"a link drawn as a button and a link": {framed(`<div><a class="ds-btn" data-variant="outlined" href="viewer.html">Open the viewer</a>` + link + `</div>`), []string{beside(`the button "Open the viewer"`, theLink, in("div"))}},
		"in a grid":                           {framed(`<div class="ds-grid">` + link + button + `</div>`), []string{beside(theLink, theLogIn, in("div"))}},
		"in a card":                           {framed(`<div class="ds-card">` + link + button + `</div>`), []string{beside(theLink, theLogIn, in("div"))}},
		"in the page frame":                   {`<main class="ds-page">` + link + button + `</main>`, []string{beside(theLink, theLogIn, in("main"))}},
		"three in a run":                      {framed(`<div>` + link + button + join + `</div>`), []string{beside(theLink, theLogIn, in("div"))}},
		"two runs in one element": {framed(`<div>` + link + button + `<hr/>` + cancel + join + `</div>`),
			[]string{beside(theLink, theLogIn, in("div")), beside(`the button "Cancel"`, `the link "Join"`, in("div"))}},
		"two elements": {framed(`<div>` + link + button + `</div><section>` + cancel + join + `</section>`),
			[]string{beside(theLink, theLogIn, in("div")), beside(`the button "Cancel"`, `the link "Join"`, in("section"))}},
		"a button named by its label": {framed(`<div>` + link + `<button class="ds-btn" data-variant="outlined" type="button" aria-label="Close the notice">` + icon + `</button></div>`),
			[]string{beside(theLink, `the button "Close the notice"`, in("div"))}},
		"a link named by its picture": {framed(`<div><a href="home.html"><img class="ds-image" src="logo/logo.svg" alt="Example Studio"/></a>` + button + `</div>`),
			[]string{beside(`the link "Example Studio"`, theLogIn, in("div"))}},
		"a button with no words": {framed(`<div>` + link + `<button class="ds-btn" data-variant="outlined" type="button">` + icon + `</button></div>`),
			[]string{beside(theLink, "a button with no words", in("div"))}},
		"a link of many words": {framed(`<div><a class="ds-link" href="viewer.html">See every photo of the summer of 2026</a>` + button + `</div>`),
			[]string{beside(`the link "See every photo of the summer"`, theLogIn, in("div"))}},
		"a link of one long word": {framed(`<div><a class="ds-link" href="viewer.html">` + strings.Repeat("galleries", 7) + `</a>` + button + `</div>`),
			[]string{beside(`the link "`+strings.Repeat("galleries", 7)[:48]+`"`, theLogIn, in("div"))}},
		"markup that is not well formed": {framed(`<div>` + link + button + `</div><p>one<br></p>`), []string{notWellFormed}},
	} {
		problemsOf(t, name, CheckPrototype(c.body, protoCtx()).Problems, c.want...)
	}

	// In a shell the navigation lays its children out in a row with a gap, so it counts as one.
	const (
		galleries = `<a href="home.html">Galleries</a>`
		menu      = `<button class="ds-btn" data-variant="outlined" type="button">Menu</button>`
	)
	menuBeside := func(where string) string { return beside(`the link "Galleries"`, `the button "Menu"`, where) }
	problemsOf(t, "in the navigation", CheckShell(`<header><nav class="ds-nav">`+galleries+menu+`</nav></header>`, protoCtx()).Problems)
	problemsOf(t, "in a header", CheckShell(`<header>`+galleries+menu+`</header>`, protoCtx()).Problems, menuBeside(in("header")))
	problemsOf(t, "at the root of a shell", CheckShell(galleries+menu, protoCtx()).Problems, menuBeside("at the root of the markup, in neither a row nor a stack"))

	// An outline is read with no design input and holds the same rule: the classes are in the markup.
	escaped := func(markup string) string { return strings.ReplaceAll(markup, `"`, `\"`) }
	doc := strings.Replace(outlineDoc, outlineHeader, escaped(`<header>`+galleries+menu+`</header>`), 1)
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err == nil || !strings.Contains(err.Error(), "/shells/0/header: "+menuBeside(in("header"))) {
		t.Errorf("an outline with a link beside a button in a shell: Decode() = %v, want the reason", err)
	}
	doc = strings.Replace(outlineDoc, outlineHeader, escaped(`<header><nav class="ds-nav">`+galleries+menu+`</nav></header>`), 1)
	if _, err := Decode[UIOutline](ContractUIOutline, []byte(doc)); err != nil {
		t.Errorf("an outline with a link beside a button in the navigation: Decode() = %v, want it read", err)
	}
}
