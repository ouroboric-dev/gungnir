package schema

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
)

// The static rules of the measured check (spec §4.2): what a prototype holds, at any width. They are the word
// budgets, one primary button in a section, and a link beside a button in a row or a stack. The walk of
// prototypeChecker.body tells them of each element that opens, of each text and of each element that closes, and they
// keep one element for each open one. A reason is given when the element it is about closes, so the reasons are in
// the order of the markup, as the other reasons are. None is given for markup that is not well formed: its tree is
// not whole, so a count of it is not true.
//
// Every element counts, one with the attribute hidden too: the check reads the markup and draws nothing.

// MaxParagraphWords is the most words a paragraph (a p element, with all it holds) has, in a prototype and in a shell.
const MaxParagraphWords = 30

// MaxPrototypeWords is the most words a prototype has: the text of everything in its main, with headings, labels,
// buttons, list items and table cells. The text of an option is not counted, and no attribute is. A screen's
// prototype and each state's are counted alone, and a shell has no budget of its own.
const MaxPrototypeWords = 90

const (
	buttonClass     = "ds-btn"   // a link with it is drawn as a button
	secondaryButton = "outlined" // the secondary button, whatever the primary variant (brand tools spec §5.5)
	nameWords       = 6          // the first words that name an element in a reason
	nameLength      = 48         // and the most characters of them
)

// rowClasses are the classes that set the space between the children of an element: a row and a stack, and the
// navigation of a shell, which the reference stylesheet lays out as a row with a gap. A grid is not one of them: it
// is for equal columns.
var rowClasses = []string{"ds-row", "ds-stack", navClass}

// element is what the static rules keep of an open element.
type element struct {
	name    string
	classes []string
	kind    string // "link", "button" or "": a button is a button element or a link with the class ds-btn
	primary bool   // a button of the company's variant

	// Its words. said is the text of a paragraph, a heading, a link or a button, with all it holds. A link or a button
	// with no text is named by its aria-label, or by the alt of the first picture in it.
	collects   bool
	said       strings.Builder
	label, alt string

	// As the parent of a link and a button.
	text   bool        // it holds text of its own, so a link in it is in a sentence
	last   *element    // its last child, when that is a link or a button and no other element followed
	named  bool        // the run of links and buttons that last ends has its reason
	beside [][2]string // a link and a button that follow each other, each as its name in a reason

	// As a section, or as the markup outside any section.
	heading string   // the first words of its first heading
	buttons []string // its primary buttons, each as its first words
}

// firstWords returns the first words of text, as a reason names an element.
func firstWords(text string) string {
	words := strings.Fields(text)
	text = strings.Join(words[:min(len(words), nameWords)], " ")
	if r := []rune(text); len(r) > nameLength {
		text = strings.TrimSpace(string(r[:nameLength]))
	}
	return text
}

// words returns the first words of e: of its text, or else of its aria-label, or else of the alt of a picture in it.
func (e *element) words() string {
	for _, text := range []string{e.said.String(), e.label, e.alt} {
		if first := firstWords(text); first != "" {
			return first
		}
	}
	return ""
}

// attribute returns the value of the attribute key, as the first of attrs that has the name gives it, or "".
func attribute(attrs []xml.Attr, key string) string {
	for _, a := range attrs {
		if a.Name.Space == "" && a.Name.Local == key {
			return a.Value
		}
	}
	return ""
}

func isHeading(name string) bool {
	return len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6'
}

// static adds a reason of a static rule. result leaves these out of markup that is not well formed.
func (c *prototypeChecker) static(format string, args ...any) {
	c.statics = append(c.statics, len(c.problems))
	c.add(format, args...)
}

// opened tells the static rules that element name opened. The body the walk wraps the markup in is the first.
func (c *prototypeChecker) opened(name string, attrs []xml.Attr) {
	e := &element{name: name, classes: strings.Fields(attribute(attrs, "class")), label: attribute(attrs, "aria-label")}
	switch {
	case name == "button", name == "a" && slices.Contains(e.classes, buttonClass):
		e.kind = "button"
		// A company whose button is outlined has one variant for its primary and its secondary button: the markup does
		// not say which a button is, so its buttons are not counted.
		primary := c.ctx.PrimaryButton
		e.primary = primary != "" && primary != secondaryButton && attribute(attrs, "data-variant") == primary
	case name == "a":
		e.kind = "link"
	}
	e.collects = e.kind != "" || name == "p" || isHeading(name)
	switch name {
	case "br":
		c.say(" ") // a line break parts two words
	case "img":
		for _, around := range c.els {
			if around.kind != "" && around.alt == "" {
				around.alt = attribute(attrs, "alt")
			}
		}
	}
	c.els = append(c.els, e)
}

// say gives text to the open elements that collect their words. A paragraph inside a paragraph keeps its own: a
// browser ends the outer one where the inner one starts.
func (c *prototypeChecker) say(text string) {
	inner := false
	for _, e := range slices.Backward(c.els) {
		if e.collects && !(e.name == "p" && inner) {
			e.said.WriteString(text)
		}
		inner = inner || e.name == "p"
	}
}

// text tells the static rules of text in the innermost open element. The text of an option is not shown on the page
// until a person opens the list, so it is no text of the prototype. Each text is counted alone, so a word that an
// element parts counts as its pieces in the prototype, and as one word in its paragraph.
func (c *prototypeChecker) text(text string) {
	if len(c.els) == 0 || slices.ContainsFunc(c.els, func(e *element) bool { return e.name == "option" }) {
		return
	}
	c.say(text)
	n := len(strings.Fields(text))
	if n == 0 {
		return
	}
	c.els[len(c.els)-1].text = true
	if slices.ContainsFunc(c.els, func(e *element) bool { return e.name == "main" }) {
		c.words += n
	}
}

// group returns the open section nearest to the innermost element, or the body: the markup outside any section.
func (c *prototypeChecker) group() *element {
	for _, e := range slices.Backward(c.els) {
		if e.name == "section" {
			return e
		}
	}
	return c.els[0]
}

// closed tells the static rules that the innermost open element closed, and gives the reasons that are about it.
func (c *prototypeChecker) closed() {
	e := c.els[len(c.els)-1]
	c.els = c.els[:len(c.els)-1]
	root := len(c.els) == 0

	if n := len(strings.Fields(e.said.String())); e.name == "p" && n > MaxParagraphWords {
		c.static("the paragraph that starts %q has %d words, and a paragraph holds at most %d: say it in fewer words", e.words(), n, MaxParagraphWords)
	}
	if !e.text && !slices.ContainsFunc(e.classes, func(class string) bool { return slices.Contains(rowClasses, class) }) {
		where := "in a <" + e.name + "> that is neither a row nor a stack"
		if root {
			where = "at the root of the markup, in neither a row nor a stack"
		}
		for _, pair := range e.beside {
			c.static("%s and %s follow each other %s: put them in an element with the class ds-row or ds-stack, which sets the space between them", pair[0], pair[1], where)
		}
	}
	if (e.name == "section" || root) && len(e.buttons) > 1 {
		where := "the markup outside any section"
		switch {
		case root:
		case e.heading == "":
			where = "a section with no heading"
		default:
			where = fmt.Sprintf("the section %q", e.heading)
		}
		c.static(`%s holds %d %s buttons (%s), and it holds at most one, the button of its main action: the secondary button is %s, so give the others data-variant="%[5]s"`,
			where, len(e.buttons), c.ctx.PrimaryButton, strings.Join(e.buttons, ", "), secondaryButton)
	}
	if root {
		return
	}

	words := e.words()
	if group := c.group(); isHeading(e.name) && group.heading == "" {
		group.heading = words
	}
	if e.primary {
		said := "one with no words"
		if words != "" {
			said = fmt.Sprintf("%q", words)
		}
		group := c.group()
		group.buttons = append(group.buttons, said)
	}

	parent := c.els[len(c.els)-1]
	if e.kind == "" {
		parent.last, parent.named = nil, false
		return
	}
	if parent.last != nil && parent.last.kind != e.kind && !parent.named {
		parent.beside = append(parent.beside, [2]string{parent.last.called(), e.called()})
		parent.named = true // one reason for a run of links and buttons, about its first two
	}
	parent.last = e
}

// called names a link or a button in a reason, by its first words.
func (e *element) called() string {
	if words := e.words(); words != "" {
		return fmt.Sprintf("the %s %q", e.kind, words)
	}
	return "a " + e.kind + " with no words"
}

// budget checks the words of a whole prototype, when its walk is over.
func (c *prototypeChecker) budget() {
	if c.words > MaxPrototypeWords {
		c.static("the prototype has %d words, and a prototype holds at most %d, with its headings, its labels and its buttons counted: show less, and say it in fewer words", c.words, MaxPrototypeWords)
	}
}
