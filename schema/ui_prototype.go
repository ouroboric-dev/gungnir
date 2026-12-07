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

// The rules a UI prototype's markup follows (spec §4.2). The session writes the body of a page as XHTML; the check below
// reads it as a tree, refuses whatever is not on these lists, and writes the tree again. Odin's join runs the check, and
// a session that writes a prototype reads the same lists through PrototypeElements, PrototypeAttributes and
// PrototypeImages. The header and the footer of a shell are markup under the same rules: CheckShell reads them.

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
	prototypeImages   = []string{"logo/logo.svg", "logo/logo-dark.svg", "placeholder.svg"}
)

const prototypeSVG = "http://www.w3.org/2000/svg"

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

// PrototypeImages lists the pictures a prototype may show: the values of an img's src.
func PrototypeImages() []string { return slices.Clone(prototypeImages) }

// PrototypeContext is what the design gives the check of one page.
type PrototypeContext struct {
	Classes           []string            // the classes the reference's components.css styles
	Parts             map[string][]string // the parts of each recipe of the design, by component name
	Screens           []string            // the ids of the screens a link may go to
	ProductComponents []string            // the product components the screen of the page lists
}

// PrototypeResult is what CheckPrototype found in a page.
type PrototypeResult struct {
	Body     string   // the body as it may be written into a page: the tree again, with what is not kept left out
	Problems []string // every problem, each as a sentence for the session that wrote the page
	Shown    []string // the product components the page holds, sorted
}

// CheckPrototype reads body, the markup of a page's body, against ctx. It refuses markup that is not well-formed XHTML,
// and an element, an attribute, a class, a component, a part, a link or a picture that is not on the lists. It stops
// at markup that is not well formed, with an empty Body.
func CheckPrototype(body string, ctx PrototypeContext) PrototypeResult {
	return newPrototypeChecker(ctx).result(body)
}

// CheckShell reads markup, the header or the footer of a shell (spec §4.2), under the rules of a prototype's markup:
// the elements, attributes, classes, links and pictures of CheckPrototype, with ctx.Classes and ctx.Screens. A shell is
// written around every screen that names it and before any recipe is, so it shows base components only: a product
// component and a part of a recipe are refused, and ctx.Parts and ctx.ProductComponents are not read. Body is the
// markup as Odin may write it into a page.
//
// UIOutline.Check and UI.Check run the same check with the screens of their own document and without the classes,
// which only the design input holds. Odin, which has it, calls CheckShell with them.
func CheckShell(markup string, ctx PrototypeContext) PrototypeResult {
	c := newPrototypeChecker(PrototypeContext{Classes: ctx.Classes, Screens: ctx.Screens})
	c.shell = true
	return c.result(markup)
}

// shellProblems is CheckShell for a document that is read with no design input: a link goes to one of screens, and a
// class is not checked.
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
	shell    bool // the markup is a shell's: it shows base components only
	anyClass bool // the check has no design input: it does not know the classes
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
	return PrototypeResult{Body: out, Problems: c.problems, Shown: slices.Sorted(maps.Keys(c.shown))}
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
			return ""
		}
		switch x := t.(type) {
		case xml.StartElement:
			if closed {
				c.add("the markup is not well-formed XHTML: it closes the body the page puts it in")
				return ""
			}
			if len(open) == 0 {
				open, within = append(open, "body"), append(within, "")
				continue
			}
			name := x.Name.Local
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
			out.WriteString("<" + name)
			component := c.attributes(&out, name, allowed, x.Attr, within)
			out.WriteString(">")
			open, within = append(open, x.Name.Local), append(within, component)
		case xml.EndElement:
			name := open[len(open)-1]
			open, within = open[:len(open)-1], within[:len(within)-1]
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
				return ""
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
// element is, or "". within holds the components of the elements around it.
func (c *prototypeChecker) attributes(out *strings.Builder, name string, allowed []string, attrs []xml.Attr, within []string) string {
	component, part := "", ""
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
			for _, class := range strings.Fields(a.Value) {
				if !c.anyClass && !c.classes[class] {
					c.add("the class %s is not one of the reference's components.css; style a part of your own with a recipe", class)
				}
			}
		case "href":
			if !c.link(a.Value) {
				c.add("href %q: a link goes to a place on the page (#id) or to the page of a screen (<id>.html)", a.Value)
			}
		case "src":
			if !slices.Contains(prototypeImages, a.Value) {
				c.add("src %q: a picture is one of %s", a.Value, strings.Join(prototypeImages, ", "))
			}
		case "data-component":
			component = a.Value
		case "data-part":
			part = a.Value
		}
		out.WriteString(" " + key + `="` + html.EscapeString(a.Value) + `"`)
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
