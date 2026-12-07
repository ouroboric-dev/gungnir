package schema

import (
	"slices"
	"testing"
)

// The rendered rules of the measured check (delta §4.2) have their numbers here, and the widths of the light
// pictures are the widths a review judges: one list.
func TestTheRenderedRulesHaveTheirNumbers(t *testing.T) {
	got := []int{MinSideGap, MinPressableGap, MinLoneLinkHeight, MinBlockGap, DarkWidth}
	if want := []int{12, 8, 24, 4, 390}; !slices.Equal(got, want) {
		t.Errorf("the side gap, the pressable gap, the lone link's height, the block gap and the dark width are %v, want %v", got, want)
	}
	if !slices.Contains(ReviewWidths(), DarkWidth) {
		t.Errorf("the dark picture is %d pixels wide, which is none of the widths a review judges, %v", DarkWidth, ReviewWidths())
	}
}

// The character limit of a line is read from the stylesheet's text: the max-width, in ch, of the rule for the plain
// text of the page frame. No other file holds the number.
func TestTheLineLimitIsReadFromTheStylesheet(t *testing.T) {
	const rule = `.ds-page :where(p, li, dt, dd):where(:not([class])) { max-width: 65ch; }`
	sheet := func(rule string) string {
		return `.ds-page { box-sizing: border-box; width: 100%; max-width: 72rem; margin-inline: auto; }
.ds-page[data-width="narrow"] { max-width: 30rem; }
.ds-page :where(h1, h2, h3, p, ul, ol, dl, dd, figure) { margin: 0; }
` + rule + `
.ds-page :where(ul, ol):where(:not([class])) { padding-inline-start: var(--space-4); }
.ds-page :where(input, select, textarea) { box-sizing: border-box; min-width: 0; max-width: 100%; }
`
	}
	read := map[string]struct {
		css  string
		want int
	}{
		"the rule as the design system writes it": {sheet(rule), 65},
		"the rule alone":                         {rule, 65},
		"another number":                         {sheet(`.ds-page :where(p, li, dt, dd):where(:not([class])) { max-width: 72ch; }`), 72},
		"no white space":                         {sheet(`.ds-page :where(p,li,dt,dd):where(:not([class])){max-width:65ch}`), 65},
		"more white space":                       {sheet(".ds-page\n  :where( p , li , dt , dd ):where(:not([class]))\n{\n  max-width : 65ch ;\n}"), 65},
		"other declarations in the rule":         {sheet(`.ds-page :where(p, li, dt, dd):where(:not([class])) { margin: 0; max-width: 65ch; text-wrap: pretty; }`), 65},
		"more elements in the list":              {sheet(`.ds-page :where(blockquote, p, li, dt, dd, figcaption):where(:not([class])) { max-width: 65ch; }`), 65},
		"the rule in a comment, before the rule": {sheet("/* was: .ds-page :where(p, li) { max-width: 80ch; } */\n" + rule), 65},
	}
	for name, c := range read {
		if got := LineChars(c.css); got != c.want {
			t.Errorf("%s: LineChars() = %d, want %d", name, got, c.want)
		}
	}
	none := map[string]string{
		"an empty stylesheet":                   ``,
		"a stylesheet with no such rule":        sheet(``),
		"a width in another unit":               sheet(`.ds-page :where(p, li, dt, dd):where(:not([class])) { max-width: 40rem; }`),
		"a width that is no whole number":       sheet(`.ds-page :where(p, li, dt, dd):where(:not([class])) { max-width: 65.5ch; }`),
		"another property":                      sheet(`.ds-page :where(p, li, dt, dd):where(:not([class])) { min-width: 65ch; }`),
		"a list with no paragraph":              sheet(`.ds-page :where(pre, li, dt, dd):where(:not([class])) { max-width: 65ch; }`),
		"a rule of another class":               sheet(`.ds-page-wide :where(p, li, dt, dd):where(:not([class])) { max-width: 65ch; }`),
		"a rule outside the page frame":         sheet(`:where(p, li, dt, dd):where(:not([class])) { max-width: 65ch; }`),
		"the rule in a comment, and no rule":    sheet(`/* .ds-page :where(p, li, dt, dd):where(:not([class])) { max-width: 65ch; } */`),
		"the width in the next rule, not in it": sheet(`.ds-page :where(p, li, dt, dd):where(:not([class])) { margin: 0; } .ds-card { max-width: 65ch; }`),
	}
	for name, css := range none {
		if got := LineChars(css); got != 0 {
			t.Errorf("%s: LineChars() = %d, want 0", name, got)
		}
	}
}
