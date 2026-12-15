package schema

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// The rules a UI prototype's markup follows (spec §4.2). The session writes the main of a page as XHTML; the check below
// reads it as a tree, refuses whatever is not on these lists, and writes the tree again. Odin's join runs the check, and
// a session that writes a prototype reads the same lists through PrototypeElements, PrototypeAttributes and
// PrototypeImages. The header and the footer of a shell are markup under the same rules: CheckShell reads them.
//
// A prototype is laid out with the layout classes of the design input's reference stylesheet (brand tools spec §5.5):
// it is one main element, and the content of main sits in one page frame, the class ds-page. A shell holds the
// navigation and no main, and is in no frame. The stylesheet is the list: Odin reads the class names and the steps of
// data-gap from it (GapSteps), and refuses a design input that lacks a layout class (LayoutRefusal).
//
// The check also holds the static rules of the measured check, which need no drawing: the word budgets, one primary
// button in a section, and a link beside a button in a row or a stack (ui_prototype_static.go).

// prototypeElements are the elements a prototype may use, each with the attributes it takes beside the ones every
// element takes.
var prototypeElements = map[string][]string{
	"div": nil, "span": nil, "p": nil, "h1": nil, "h2": nil, "h3": nil, "h4": nil, "h5": nil, "h6": nil,
	"ul": nil, "ol": {"start"}, "li": nil, "dl": nil, "dt": nil, "dd": nil,
	"nav": nil, "header": nil, "main": nil, "footer": nil, "section": nil, "article": nil, "aside": nil,
	"figure": nil, "figcaption": nil, "strong": nil, "em": nil, "small": nil, "br": nil, "hr": nil, "time": {"datetime"},
	"a":        {"href"},
	"img":      {"src", "alt", "width", "height"},
	"button":   {"type", "disabled"},
	"label":    {"for"},
	"input":    {"type", "name", "value", "placeholder", "checked", "disabled", "readonly", "required"},
	"textarea": {"name", "placeholder", "rows", "disabled", "readonly", "required"},
	"select":   {"name", "disabled", "required"},
	"option":   {"value", "selected", "disabled"},
	"table":    nil, "caption": nil, "thead": nil, "tbody": nil, "tr": nil, "th": {"colspan", "rowspan", "scope"}, "td": {"colspan", "rowspan"},
	"svg":  {"viewBox", "width", "height", "focusable"},
	"path": {"d"},
}

// prototypeEvery names the attributes every element takes, beside data-* and aria-*.
var prototypeEvery = []string{"class", "id", "role", "title", "tabindex", "lang", "hidden"}

var (
	prototypeVoids    = []string{"br", "hr", "img", "input"}
	prototypePrefixed = regexp.MustCompile(`^(data|aria)-[a-z0-9-]+$`)
	prototypeFragment = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)
	prototypeLogos    = []string{"logo/logo.svg", "logo/mark.svg"} // each has a file of dark mode beside it
	prototypeImages   = append(slices.Clone(prototypeLogos), "placeholder.svg")
	layoutClasses     = []string{pageClass, "ds-stack", "ds-row", "ds-grid"}
	gapClasses        = layoutClasses[1:]
	gapRule           = regexp.MustCompile(`\[data-gap="([0-9]+)"\]`)
)

const (
	prototypeSVG = "http://www.w3.org/2000/svg"
	pageClass    = "ds-page"    // the page frame
	navClass     = "ds-nav"     // the navigation, which belongs to a shell
	navComponent = "navigation" // the same, as a base component
)

// PrototypeElements lists the elements a prototype may use, each with the attributes it takes beside the ones
// PrototypeAttributes lists (and data-* and aria-*). It is a copy.
func PrototypeElements() map[string][]string {
	out := make(map[string][]string, len(prototypeElements))
	for k, v := range prototypeElements {
		out[k] = slices.Clone(v)
	}
	return out
}

// PrototypeAttributes lists the attributes every element of a prototype takes, beside data-* and aria-*.
func PrototypeAttributes() []string { return slices.Clone(prototypeEvery) }

// PrototypeImages lists the pictures a prototype may show: the values of an img's src. A logo and a mark are named by
// their file of light mode: Odin's page shows the file of the mode (DarkImage). The names are fixed, so the check
// does not know whether the company has a mark: Odin, which holds the design input, refuses logo/mark.svg when the
// file is missing.
func PrototypeImages() []string { return slices.Clone(prototypeImages) }

// DarkImage returns the file of dark mode of light, a logo or a mark of PrototypeImages: its name with -dark before
// .svg (brand tools spec). It returns "" for a picture that has one file for both modes, and for any other name.
func DarkImage(light string) string {
	if !slices.Contains(prototypeLogos, light) {
		return ""
	}
	return strings.TrimSuffix(light, ".svg") + "-dark.svg"
}

// lightImage returns the logo or the mark that dark is the file of dark mode of, or "".
func lightImage(dark string) string {
	for _, light := range prototypeLogos {
		if DarkImage(light) == dark {
			return light
		}
	}
	return ""
}

// iconNames is the minimum list of icons every product may name (brand tools spec §5.10): the company's icon set has
// each of them, in its identity's icons/ folder, and a product draws one by its name (change product-icons).
var iconNames = []string{"check", "lock", "sun", "moon", "heart", "trash", "pencil", "upload", "download", "eye", "eye-off",
	"search", "menu", "close", "plus", "chevron-left", "chevron-right", "chevron-down", "user", "settings", "image",
	"link", "share", "calendar", "star", "alert", "info", "minus", "fit", "monitor", "pause", "file"}

// IconNames lists the icons a prototype and a product may name, in the brand tools spec's order. It is a copy: the
// fallback for a check with no design input; with one, the icons the design input holds decide (B-470).
func IconNames() []string { return slices.Clone(iconNames) }

// LayoutClasses lists the layout classes the reference stylesheet of a design input holds (brand tools spec §5.5):
// the page frame, a stack, a row and a grid. A prototype uses them as it uses any class of the stylesheet, through
// PrototypeContext.Classes. It is a copy.
func LayoutClasses() []string { return slices.Clone(layoutClasses) }

// MissingLayoutClasses lists the layout classes that classes, the class names of a reference stylesheet, lacks, in
// the order of LayoutClasses.
func MissingLayoutClasses(classes []string) []string {
	var missing []string
	for _, class := range layoutClasses {
		if !slices.Contains(classes, class) {
			missing = append(missing, class)
		}
	}
	return missing
}

// LayoutRefusal says why a design input is refused whose reference stylesheet holds classes, or returns "" for one
// that holds every layout class. The design input's check is Odin's: this is its reason.
func LayoutRefusal(classes []string) string {
	missing := MissingLayoutClasses(classes)
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("the reference's components.css has no %s: a design input holds the layout classes %s, so regenerate its reference",
		strings.Join(missing, ", "), strings.Join(layoutClasses, ", "))
}

// GapSteps reads the steps data-gap takes from stylesheet, the text of a reference's components.css: the number of
// each [data-gap="N"] selector, once, in the stylesheet's order. The stylesheet holds one such rule for each step of
// the company's spacing scale, and no other file lists them.
func GapSteps(stylesheet string) []string {
	var steps []string
	for _, m := range gapRule.FindAllStringSubmatch(stylesheet, -1) {
		if !slices.Contains(steps, m[1]) {
			steps = append(steps, m[1])
		}
	}
	return steps
}

// PrototypeContext is what the design gives the check of one page.
type PrototypeContext struct {
	Classes           []string            // the classes the reference's components.css styles
	Parts             map[string][]string // the parts of each recipe of the design, by component name
	Screens           []string            // the ids of the screens a link may go to
	ProductComponents []string            // the product components the screen of the page lists
	GapSteps          []string            // the steps data-gap takes, as GapSteps reads them; with none, the value is not checked
	PrimaryButton     string              // the button variant the company chose (tokens.json components.button); with none, the buttons are not counted
	Icons             []string            // the icons the design input holds (icons/<name>.svg), added ones included; none when the company has no icon set
}

// PrototypeResult is what CheckPrototype found in a page.
type PrototypeResult struct {
	Body     string   // the markup as it may be written into a page: the tree again, with what is not kept left out
	Problems []string // every problem, each as a sentence for the session that wrote the page
	Shown    []string // the product components the page holds, sorted
}

// CheckPrototype reads body, the prototype of a screen or of a state, against ctx. It refuses markup that is not
// well-formed XHTML, and an element, an attribute, a class, a component, a part, a link or a picture that is not on the
// lists. It stops at markup that is not well formed, with an empty Body.
//
// The prototype is one main element, since Odin writes the shell around it, and it does not hold the navigation: an
// element with the class ds-nav or data-component="navigation". The content of main sits in one page frame: one
// element has the class ds-page, and it is main itself or the only element in main, with nothing beside it.
// data-width is the frame's, and only as narrow. data-gap is for an element with the class ds-stack, ds-row or ds-grid,
// and its value is one of ctx.GapSteps when the context has any. A logo or a mark is named by its file of light mode.
// An icon is an empty <svg data-icon="NAME"/>, with no size of its own: NAME is one of ctx.Icons, the icons the
// design input holds, added ones included (with no design input, one of IconNames, the fallback); Odin draws it.
//
// The static rules of the measured check hold too. A paragraph has at most MaxParagraphWords words, and the prototype
// at most MaxPrototypeWords. A section holds at most one button of the variant ctx.PrimaryButton, and so do the
// buttons in no section, taken together; a context with no variant, or with outlined, does not count them. A link and a
// button that follow each other, with nothing but white space between them, are in an element with the class ds-row
// or ds-stack, unless that element holds text of its own. None of these is said of markup that is not well formed.
func CheckPrototype(body string, ctx PrototypeContext) PrototypeResult {
	return newPrototypeChecker(ctx).result(body)
}

// CheckShell reads markup, the header or the footer of a shell (spec §4.2), under the rules of a prototype's markup:
// the elements, attributes, classes, links and pictures of CheckPrototype, with ctx.Classes, ctx.Screens,
// ctx.GapSteps and ctx.PrimaryButton. A shell is written around every screen that names it and before any recipe is, so it shows base
// components only: a product component and a part of a recipe are refused, and ctx.Parts and ctx.ProductComponents
// are not read. Body is the markup as Odin may write it into a page.
//
// A shell is what is around main, so it differs from a prototype in three ways: it holds the navigation, it is in no
// page frame (it needs no ds-page, and its data-width is not read), and a main element in it is refused. The rules of
// data-gap and of the logo hold in it as in a prototype.
//
// Of the static rules, a shell keeps the paragraph's budget, the one primary button (its header and its footer are
// each read alone, and have no section as a rule) and the link beside a button, where the navigation, the class
// ds-nav, is a row of its own. It has no word budget of its own.
//
// UIOutline.Check and UI.Check run the same check with the screens of their own document and without the classes, the
// steps and the button variant, which only the design input holds. Odin, which has it, calls CheckShell with them.
func CheckShell(markup string, ctx PrototypeContext) PrototypeResult {
	c := newPrototypeChecker(PrototypeContext{Classes: ctx.Classes, Screens: ctx.Screens, GapSteps: ctx.GapSteps, PrimaryButton: ctx.PrimaryButton, Icons: ctx.Icons})
	c.shell = true
	return c.result(markup)
}

// shellProblems is CheckShell for a document that is read with no design input: a link goes to one of screens, a
// class is not checked, the value of data-gap is not read, and the primary buttons are not counted.
func shellProblems(markup string, screens []string) []string {
	c := newPrototypeChecker(PrototypeContext{Screens: screens})
	c.shell, c.anyClass = true, true
	return c.result(markup).Problems
}

type prototypeChecker struct {
	ctx      PrototypeContext
	classes  map[string]bool
	shown    map[string]bool
	problems []string
	shell    bool // the markup is a shell's: it shows base components only, and it is around main
	anyClass bool // the check has no design input: it does not know the classes
	broken   bool // the markup is not well formed: the walk stopped, and the tree is not whole
	icon     int  // how deep the open <svg data-icon> is, 0 when none is open: it holds nothing
	iconName string

	// What the walk saw of the one main and its page frame. Depth 1 is the root of the markup.
	root     []string    // the elements at the root, each as <name>
	rootText bool        // text at the root
	inRoot   int         // the elements that an element at the root holds
	inText   bool        // text that an element at the root holds
	pages    []pageFrame // the elements with the class ds-page

	// What the walk keeps for the static rules (ui_prototype_static.go).
	els     []*element // the open elements, the wrapping body first
	words   int        // the words in main
	statics []int      // the places in problems of the reasons of the static rules
}

// pageFrame is an element with the class ds-page: its name and how deep it is.
type pageFrame struct {
	name  string
	depth int
}

func newPrototypeChecker(ctx PrototypeContext) *prototypeChecker {
	c := &prototypeChecker{ctx: ctx, classes: map[string]bool{}, shown: map[string]bool{}}
	for _, class := range ctx.Classes {
		c.classes[class] = true
	}
	return c
}

func (c *prototypeChecker) result(body string) PrototypeResult {
	out := c.body(body)
	if !c.shell && !c.broken {
		c.frame()
		c.budget()
	}
	if c.broken { // the tree is not whole: what the static rules counted of it is not true
		whole := c.problems
		c.problems = nil
		for i, problem := range whole {
			if !slices.Contains(c.statics, i) {
				c.problems = append(c.problems, problem)
			}
		}
	}
	return PrototypeResult{Body: out, Problems: c.problems, Shown: slices.Sorted(maps.Keys(c.shown))}
}

// frame checks what the walk saw of a prototype: it is one main element, and the content of main sits in one page
// frame. Where the frame is can be said only of a prototype that is one main.
func (c *prototypeChecker) frame() {
	oneMain := len(c.root) == 1 && c.root[0] == "<main>" && !c.rootText
	if !oneMain {
		holds := strings.Join(c.root, ", ")
		switch {
		case holds == "" && c.rootText:
			holds = "text"
		case holds == "":
			holds = "nothing"
		case c.rootText:
			holds += " and text"
		}
		c.add("a prototype is one <main> element, and this one holds %s at its root: Odin writes the shell, the header before <main> and the footer after it, so a prototype holds only <main>", holds)
	}
	const rule = "the content of <main> sits in one page frame, the class " + pageClass + " on <main> itself or on the only element in <main>, and nothing is outside it"
	switch {
	case len(c.pages) == 0:
		c.add("no element has the class %s: %s", pageClass, rule)
	case len(c.pages) > 1:
		c.add("%d elements have the class %s: %s", len(c.pages), pageClass, rule)
	case !oneMain || c.pages[0].depth == 1:
	case c.pages[0].depth > 2:
		c.add("the class %s is on a <%s> that is not a child of <main>: %s", pageClass, c.pages[0].name, rule)
	case c.inRoot > 1 || c.inText:
		c.add("<main> holds something beside the element with the class %s: %s", pageClass, rule)
	}
}

func (c *prototypeChecker) add(format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, args...))
}

func (c *prototypeChecker) body(src string) string {
	d := xml.NewDecoder(strings.NewReader("<body>" + src + "</body>"))
	d.Entity = xml.HTMLEntity
	var out strings.Builder
	var open []string   // the names of the open elements, the wrapping body first
	var within []string // for each open element, the data-component it is, or ""
	closed := false
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out.String()
		}
		if err != nil {
			c.add("the markup is not well-formed XHTML (%v): close every element, as <br/> and <img ... />, and quote every attribute", err)
			c.broken = true
			return ""
		}
		switch x := t.(type) {
		case xml.StartElement:
			if closed {
				c.add("the markup is not well-formed XHTML: it closes the body the page puts it in")
				c.broken = true
				return ""
			}
			if len(open) == 0 {
				open, within = append(open, "body"), append(within, "")
				c.opened("body", nil)
				continue
			}
			name := x.Name.Local
			if c.icon > 0 && len(open) == c.icon {
				c.add("<svg data-icon=%q> holds nothing: Odin draws the company's icon there", c.iconName)
			}
			svg := name == "svg" || name == "path"
			allowed, ok := prototypeElements[name]
			if !ok || (x.Name.Space != "" && !(svg && x.Name.Space == prototypeSVG)) {
				if x.Name.Space != "" {
					name = x.Name.Space + ":" + name
				}
				c.add("<%s> is not an element a prototype may use", name)
			}
			if parent := open[len(open)-1]; slices.Contains(prototypeVoids, parent) {
				c.add("<%s> holds nothing", parent)
			}
			switch {
			case name != "main":
			case c.shell:
				c.add("<main> is not an element of a shell: Odin writes the header before the <main> of a screen and the footer after it")
			case slices.Contains(open[1:], "main"):
				c.add("<main> is inside <main>: a prototype is one <main> element")
			}
			switch len(open) {
			case 1:
				c.root = append(c.root, "<"+name+">")
			case 2:
				c.inRoot++
			}
			out.WriteString("<" + name)
			component := c.attributes(&out, name, allowed, x.Attr, within, len(open))
			out.WriteString(">")
			open, within = append(open, x.Name.Local), append(within, component)
			if v, ok := attr(x.Attr, "data-icon"); ok && name == "svg" && c.icon == 0 {
				c.icon, c.iconName = len(open), v
			}
			c.opened(name, x.Attr)
		case xml.EndElement:
			name := open[len(open)-1]
			if len(open) == c.icon {
				c.icon = 0
			}
			open, within = open[:len(open)-1], within[:len(within)-1]
			c.closed()
			if len(open) == 0 {
				closed = true
				continue
			}
			if !slices.Contains(prototypeVoids, name) {
				out.WriteString("</" + name + ">")
			}
		case xml.CharData:
			if closed && strings.TrimSpace(string(x)) != "" {
				c.add("the markup is not well-formed XHTML: it closes the body the page puts it in")
				c.broken = true
				return ""
			}
			c.text(string(x))
			if c.icon > 0 && len(open) == c.icon && strings.TrimSpace(string(x)) != "" {
				c.add("<svg data-icon=%q> holds nothing: Odin draws the company's icon there", c.iconName)
			}
			if strings.TrimSpace(string(x)) != "" {
				switch len(open) {
				case 1:
					c.rootText = true
				case 2:
					c.inText = true
				}
			}
			if len(open) > 0 && slices.Contains(prototypeVoids, open[len(open)-1]) && len(x) > 0 {
				c.add("<%s> holds nothing", open[len(open)-1])
			}
			out.WriteString(html.EscapeString(string(x)))
		case xml.Comment: // dropped: it shows nothing
		case xml.ProcInst:
			c.add("a prototype holds no processing instruction (<?%s)", x.Target)
		case xml.Directive:
			c.add("a prototype holds no declaration (<!...>)")
		}
	}
}

// partOf reports whether the recipe of component has part.
func (c *prototypeChecker) partOf(component, part string) bool {
	return slices.Contains(c.ctx.Parts[component], part)
}

// attributes checks the attributes of element name and writes the ones it may keep. It returns the data-component the
// element is, or "". within holds the components of the elements around it, and depth says how deep the element is: 1
// at the root of the markup.
func (c *prototypeChecker) attributes(out *strings.Builder, name string, allowed []string, attrs []xml.Attr, within []string, depth int) string {
	component, part := "", ""
	var classes []string
	var gap, width, icon *string // data-gap and data-width, which the element's classes decide; data-icon
	seen := map[string]bool{}
	for _, a := range attrs {
		key := a.Name.Local
		if key == "xmlns" && a.Name.Space == "" && name == "svg" && a.Value == prototypeSVG {
			continue // HTML knows an inline svg without it
		}
		if a.Name.Space != "" {
			key = a.Name.Space + ":" + key
		}
		if seen[key] {
			c.add("<%s> gives the attribute %s twice", name, key)
			continue
		}
		seen[key] = true
		if !slices.Contains(allowed, key) && !slices.Contains(prototypeEvery, key) && !prototypePrefixed.MatchString(key) {
			c.add("<%s> may not have the attribute %s", name, key)
			continue
		}
		switch key {
		case "class":
			classes = strings.Fields(a.Value)
			for _, class := range classes {
				if !c.anyClass && !c.classes[class] {
					c.add("the class %s is not one of the reference's components.css; style a part of your own with a recipe", class)
				}
			}
		case "href":
			if !c.link(a.Value) {
				c.add("href %q: a link goes to a place on the page (#id) or to the page of a screen (<id>.html)", a.Value)
			}
		case "src":
			if light := lightImage(a.Value); light != "" {
				c.add("src %q: name the file of light mode, %s: Odin shows the file of the mode on the page", a.Value, light)
			} else if !slices.Contains(prototypeImages, a.Value) {
				c.add("src %q: a picture is one of %s", a.Value, strings.Join(prototypeImages, ", "))
			}
		case "data-component":
			component = a.Value
		case "data-part":
			part = a.Value
		case "data-gap":
			gap = &a.Value
		case "data-width":
			width = &a.Value
		case "data-icon":
			icon = &a.Value
		}
		out.WriteString(" " + key + `="` + html.EscapeString(a.Value) + `"`)
	}
	c.layout(name, classes, gap, width, depth)
	if icon != nil {
		c.iconAttributes(name, *icon, seen)
	}
	if !c.shell && (slices.Contains(classes, navClass) || component == navComponent) {
		how := "the class " + navClass
		if !slices.Contains(classes, navClass) {
			how = `data-component="` + navComponent + `"`
		}
		c.add("<%s> is the navigation (%s): the navigation belongs to a shell, which Odin writes around <main>, so a screen's prototype does not hold it", name, how)
	}
	if part != "" && !slices.ContainsFunc(within, func(n string) bool { return c.partOf(n, part) }) {
		c.add("data-part %s is no part of the recipe of a component around it", part)
	}
	if component != "" && !slices.Contains(BaseComponents(), component) {
		_, recipe := c.ctx.Parts[component]
		switch {
		case c.shell:
			c.add("data-component %s is not a base component: a shell is around every screen that names it, so it shows base components only", component)
		case !recipe:
			c.add("data-component %s is neither a base component nor a recipe of the design", component)
		case !slices.Contains(c.ctx.ProductComponents, component):
			c.add("the page shows %s, which the screen does not list in product_components", component)
		default:
			c.shown[component] = true
		}
	}
	return component
}

// iconAttributes checks an element with data-icon: an empty <svg> naming an icon the design input holds, added
// ones included, with no size of its own. A check with no design input (anyClass) knows the copy only, as its
// fallback list, but not the company's set (B-470).
func (c *prototypeChecker) iconAttributes(name, icon string, seen map[string]bool) {
	if name != "svg" {
		c.add("data-icon is for an empty <svg>, not <%s>: write <svg data-icon=%q/>", name, icon)
		return
	}
	if seen["viewBox"] || seen["width"] || seen["height"] {
		c.add("<svg data-icon=%q> has no viewBox, width or height: the icon's own size and the design's are used", icon)
	}
	names := c.ctx.Icons
	if c.anyClass {
		names = iconNames // no design input: the copy is the fallback list (B-470)
	}
	switch {
	case !c.anyClass && len(c.ctx.Icons) == 0:
		c.add("data-icon %q: the company has not chosen its icon set (step 6f of its design system), so a prototype names no icon", icon)
	case !c.anyClass && !slices.Contains(names, icon) && slices.Contains(iconNames, icon):
		c.add("data-icon %q: the design input has no icons/%s.svg", icon, icon)
	case !slices.Contains(names, icon):
		c.add("data-icon %q is not an icon of the list: %s", icon, strings.Join(names, ", "))
	}
}

// attr returns the value of the attribute key of attrs, in no namespace.
func attr(attrs []xml.Attr, key string) (string, bool) {
	for _, a := range attrs {
		if a.Name.Space == "" && a.Name.Local == key {
			return a.Value, true
		}
	}
	return "", false
}

// layout checks what the layout classes of element name decide: data-gap, the gap of a stack, a row or a grid, and
// data-width, the width of the page frame. gap and width are nil when the element does not give them. It notes an
// element that is a page frame; a shell is in none, so its data-width is not read.
func (c *prototypeChecker) layout(name string, classes []string, gap, width *string, depth int) {
	if gap != nil {
		switch {
		case !slices.ContainsFunc(classes, func(class string) bool { return slices.Contains(gapClasses, class) }):
			c.add("<%s> may not have data-gap: only an element with the class %s or %s takes it", name, strings.Join(gapClasses[:len(gapClasses)-1], ", "), gapClasses[len(gapClasses)-1])
		case len(c.ctx.GapSteps) > 0 && !slices.Contains(c.ctx.GapSteps, *gap):
			c.add("data-gap %q is not a step of the spacing scale: use one of %s", *gap, strings.Join(c.ctx.GapSteps, ", "))
		}
	}
	if c.shell {
		return
	}
	framed := slices.Contains(classes, pageClass)
	if framed {
		c.pages = append(c.pages, pageFrame{name, depth})
	}
	if width != nil {
		switch {
		case !framed:
			c.add("<%s> may not have data-width: only the page frame, the element with the class %s, takes it", name, pageClass)
		case *width != "narrow":
			c.add(`data-width %q: the page frame takes data-width="narrow", for a page of fields, or no data-width`, *width)
		}
	}
}

// link reports whether href goes to a place on the page, or to the page of a screen, or a place on it.
func (c *prototypeChecker) link(href string) bool {
	file, fragment, found := strings.Cut(href, "#")
	if found && !prototypeFragment.MatchString(fragment) {
		return false
	}
	if file == "" {
		return found
	}
	id, ok := strings.CutSuffix(file, ".html")
	return ok && slices.Contains(c.ctx.Screens, id)
}
