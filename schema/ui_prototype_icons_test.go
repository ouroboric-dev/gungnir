package schema

import (
	"slices"
	"strings"
	"testing"
)

// The minimum list of icons every product may name (brand tools spec §5.10; change product-icons).
func TestIconNamesIsTheMinimumList(t *testing.T) {
	want := []string{"check", "lock", "sun", "moon", "heart", "trash", "pencil", "upload", "download", "eye", "eye-off",
		"search", "menu", "close", "plus", "chevron-left", "chevron-right", "chevron-down", "user", "settings", "image",
		"link", "share", "calendar", "star", "alert", "info", "minus", "fit", "monitor", "pause", "file"}
	if got := IconNames(); !slices.Equal(got, want) {
		t.Errorf("IconNames() = %v; want the brand tools spec's minimum list %v", got, want)
	}
	IconNames()[0] = "x"
	if IconNames()[0] != "check" {
		t.Error("IconNames() gives the list itself, not a copy")
	}
}

// iconCtx is protoCtx with a company that has chosen its icon set: these are the icons its design input holds.
func iconCtx() PrototypeContext {
	ctx := protoCtx()
	ctx.Icons = IconNames()
	return ctx
}

// A prototype names an icon of the company's set with an empty <svg data-icon>; Odin draws the icon there.
func TestAPrototypeNamesAnIconOfTheCompanysSet(t *testing.T) {
	r := CheckPrototype(framed(`<p>Uploaded <svg data-icon="check"/></p><button class="ds-btn" type="button"><svg data-icon="eye" aria-label="Show the password"></svg></button>`), iconCtx())
	if len(r.Problems) != 0 {
		t.Fatalf("Problems = %v", r.Problems)
	}
	for _, want := range []string{`<svg data-icon="check"></svg>`, `<svg data-icon="eye" aria-label="Show the password"></svg>`} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("Body lacks %q:\n%s", want, r.Body)
		}
	}
}

// An added icon the design input holds is nameable by its held name (B-470): the list is the design input's held
// icons, not the copy's — widget is on no minimum list, and no copy.
func TestAPrototypeNamesAnAddedIconTheDesignInputHolds(t *testing.T) {
	ctx := protoCtx()
	ctx.Icons = []string{"check", "widget"}
	r := CheckPrototype(framed(`<svg data-icon="widget"/>`), ctx)
	if len(r.Problems) != 0 {
		t.Fatalf("Problems = %v", r.Problems)
	}
}

func TestAnIconThatIsNotTheCompanysIsRefused(t *testing.T) {
	ctx := iconCtx()
	ctx.Icons = []string{"check"} // a design input that holds only the check
	for name, c := range map[string]struct {
		body string
		ctx  PrototypeContext
		want string
	}{
		"a name off the list":  {framed(`<svg data-icon="rocket"/>`), iconCtx(), `data-icon "rocket" is not an icon of the list: check, lock,`},
		"a name the set lacks": {framed(`<svg data-icon="star"/>`), ctx, `data-icon "star": the design input has no icons/star.svg`},
		"no icon set":          {framed(`<svg data-icon="check"/>`), protoCtx(), "the company has not chosen its icon set (step 6f of its design system), so a prototype names no icon"},
		"shapes inside":        {framed(`<svg data-icon="check"><path d="M1 1h2"/></svg>`), iconCtx(), `<svg data-icon="check"> holds nothing: Odin draws the company's icon there`},
		"text inside":          {framed(`<svg data-icon="check">ok</svg>`), iconCtx(), `<svg data-icon="check"> holds nothing`},
		"a viewBox":            {framed(`<svg data-icon="check" viewBox="0 0 24 24"/>`), iconCtx(), `<svg data-icon="check"> has no viewBox, width or height: the icon's own size and the design's are used`},
		"a width":              {framed(`<svg data-icon="check" width="22"/>`), iconCtx(), "has no viewBox, width or height"},
		"on another element":   {framed(`<span data-icon="check"></span>`), iconCtx(), `data-icon is for an empty <svg>, not <span>`},
		"an empty name":        {framed(`<svg data-icon=""/>`), iconCtx(), `data-icon "" is not an icon of the list`},
	} {
		r := CheckPrototype(c.body, c.ctx)
		if !slices.ContainsFunc(r.Problems, func(p string) bool { return strings.Contains(p, c.want) }) {
			t.Errorf("%s: Problems = %q, want one holding %q", name, r.Problems, c.want)
		}
	}
}

// A shell names icons as a prototype does, and a check with no design input knows the list but not the set.
func TestAShellAndACheckWithNoDesignInputNameIcons(t *testing.T) {
	if r := CheckShell(`<header><nav class="ds-nav"><svg data-icon="sun" aria-label="Light"/></nav></header>`, iconCtx()); len(r.Problems) != 0 {
		t.Errorf("CheckShell: Problems = %v", r.Problems)
	}
	if p := shellProblems(`<header><svg data-icon="moon"/></header>`, nil); len(p) != 0 {
		t.Errorf("shellProblems with no design input: %v", p)
	}
	if p := shellProblems(`<header><svg data-icon="rocket"/></header>`, nil); !slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, "not an icon of the list") }) {
		t.Errorf("shellProblems with no design input lets rocket through: %v", p)
	}
}
