package schema

import (
	"slices"
	"strings"
	"testing"
)

// protoCtx is what a design gives the check: the reference's classes, the parts of each recipe, the screen ids and the
// product components the screen lists.
func protoCtx() PrototypeContext {
	return PrototypeContext{
		Classes:           []string{"ds-nav", "ds-image", "ds-icon", "ds-btn", "ds-link"},
		Parts:             map[string][]string{"photo-grid": {"root", "tile"}},
		Screens:           []string{"home", "viewer"},
		ProductComponents: []string{"photo-grid"},
	}
}

const protoHome = `<nav class="ds-nav" data-variant="left"><img class="ds-image" src="logo/logo.svg" alt="Example Studio"/><a href="viewer.html" aria-current="page">Galleries</a></nav>
<main data-component="photo-grid"><figure data-part="tile"><img class="ds-image" data-variant="rounded" src="placeholder.svg" alt="A sample photo"/></figure>
<svg class="ds-icon" data-variant="outline" viewBox="0 0 22 22" xmlns="http://www.w3.org/2000/svg"><path d="M2 2h18v18H2z"/></svg><br/>
<p>Fish &amp; chips &lt;b&gt;</p><button class="ds-btn" data-variant="filled" type="button" disabled="disabled">Download</button></main>`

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
		"a script":                             {`<script>alert(1)</script>`, "<script> is not an element a prototype may use"},
		"a style element":                      {`<style>a{color:red}</style>`, "<style>"},
		"a stylesheet":                         {`<link rel="stylesheet" href="x.css"/>`, "<link>"},
		"a style attribute":                    {`<p style="color:red">x</p>`, "<p> may not have the attribute style"},
		"a handler":                            {`<p onclick="alert(1)">x</p>`, "onclick"},
		"a link outside":                       {`<a href="https://example.com/">x</a>`, "a link goes to a place on the page"},
		"a script link":                        {`<a href="javascript:alert(1)">x</a>`, "href"},
		"a link to no screen":                  {`<a href="checkout.html">x</a>`, "href"},
		"an image from outside":                {`<img src="//example.com/a.png" alt="x"/>`, "a picture is one of logo/logo.svg, logo/logo-dark.svg, placeholder.svg"},
		"a class of its own":                   {`<p class="hero">x</p>`, "the class hero is not one of the reference's components.css"},
		"a component no recipe makes":          {`<div data-component="lightbox"></div>`, "data-component lightbox is neither a base component nor a recipe of the design"},
		"a component the screen does not list": {`<div data-component="other"></div>`, "data-component other"},
		"a part no recipe has":                 {`<div data-component="photo-grid"><p data-part="caption"></p></div>`, "data-part caption is no part of the recipe of a component around it"},
		"markup that is not well formed":       {`<p>one<br></p>`, "the markup is not well-formed XHTML"},
		"a body closed early":                  {`</body><body><p>x</p>`, "well-formed"},
		"a declaration":                        {`<!DOCTYPE html><p>x</p>`, "a prototype holds no declaration (<!...>)"},
		"a processing instruction":             {`<?x y?><p>x</p>`, "a prototype holds no processing instruction (<?x)"},
		"an attribute given twice":             {`<p id="a" id="b">x</p>`, "<p> gives the attribute id twice"},
		"a void element with content":          {`<br><p>x</p></br>`, "<br> holds nothing"},
		"another namespace":                    {`<x:div xmlns:x="urn:x">y</x:div>`, "<urn:x:div> is not an element a prototype may use"},
	} {
		r := CheckPrototype(c.body, protoCtx())
		if !slices.ContainsFunc(r.Problems, func(p string) bool { return strings.Contains(p, c.want) }) {
			t.Errorf("%s: Problems = %q, want one holding %q", name, r.Problems, c.want)
		}
	}
}

// A component a recipe makes is shown only when the screen lists it.
func TestAProductComponentTheScreenDoesNotListIsRefused(t *testing.T) {
	ctx := protoCtx()
	ctx.ProductComponents = nil
	r := CheckPrototype(`<div data-component="photo-grid"></div>`, ctx)
	want := "the page shows photo-grid, which the screen does not list in product_components"
	if !slices.Contains(r.Problems, want) {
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
	if !slices.Equal(im, []string{"logo/logo.svg", "logo/logo-dark.svg", "placeholder.svg"}) {
		t.Errorf("PrototypeImages() = %v", im)
	}
	im[0] = "changed"
	if PrototypeImages()[0] != "logo/logo.svg" {
		t.Error("PrototypeImages() is the live list")
	}
}
