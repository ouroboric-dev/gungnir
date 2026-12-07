package schema

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The rendered rules of the measured check (spec §4.2, change ui-design-quality): what Odin refuses once it has drawn
// a prototype with the pinned browser of the web realm. Gungnir draws nothing. It holds the numbers, so Odin, the
// realm's drawing and a session's prompt read one source. The numbers are the first guesses of the change, to be
// revised after the paid runs.
//
// The light pictures are drawn at ReviewWidths(), the widths a review judges: there is no second list here. Three
// rules have no number here. Content wider than the window is refused by any amount. A button or a field is as high
// as the design system's target, which the design input holds. The character limit of a line is the stylesheet's
// (LineChars).

// MinSideGap is the least space, in pixels, between the content and a side of the window. The rule refuses content
// that is nearer: it touches the side.
const MinSideGap = 12

// MinPressableGap is the least space, in pixels, between two elements a person presses (a, button, input, select,
// textarea). The rule refuses two that are nearer.
const MinPressableGap = 8

// MinLoneLinkHeight is the least height, in pixels, of a link that stands alone. The rule refuses a lower one. A
// button and a field have the design system's target height instead.
const MinLoneLinkHeight = 24

// MinBlockGap is the least space, in pixels, between two blocks that follow each other. The rule refuses two that are
// nearer: they have no space between them.
const MinBlockGap = 4

// DarkWidth is the width, in pixels, of the picture of dark mode: the screen itself, drawn for the review and the UI
// gate. It is one of ReviewWidths().
const DarkWidth = 390

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	// lineRule is a rule for elements in the page frame: the frame's class, a :where list of elements, and the
	// declarations.
	lineRule  = regexp.MustCompile(`\.` + pageClass + `\s+:where\(([^()]*)\)[^{}]*\{([^{}]*)\}`)
	lineWidth = regexp.MustCompile(`(?:^|;)\s*max-width\s*:\s*([0-9]+)ch\s*(?:;|$)`)
)

// LineChars reads the character limit of a line in the page frame from stylesheet, the text of a reference's
// components.css: the N of max-width: Nch in the first rule for the paragraphs of the frame, which the design system
// writes as .ds-page :where(p, li, dt, dd):where(:not([class])). The list may hold other elements beside p, and the
// rule other declarations. It returns 0 for a stylesheet with no such rule; no other file holds the number. The rule
// of the rendered check refuses a paragraph line over the limit.
func LineChars(stylesheet string) int {
	for _, m := range lineRule.FindAllStringSubmatch(cssComment.ReplaceAllString(stylesheet, " "), -1) {
		elements := strings.FieldsFunc(m[1], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
		if !slices.Contains(elements, "p") {
			continue
		}
		if w := lineWidth.FindStringSubmatch(m[2]); w != nil {
			n, _ := strconv.Atoi(w[1])
			return n
		}
	}
	return 0
}
