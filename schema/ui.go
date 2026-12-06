package schema

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir"
)

// UI is the UI design stage's answer (ygg.ui/v1, Yggdrasil v0 spec §4.2): the product's screens and the flows
// between them, one static prototype of each screen, and the product's own components as recipes from the tokens
// of the design input. Odin renders ui.md and the prototype pages. With Blocked set, the content fields may be empty.
type UI struct {
	Title      string           `json:"title,omitempty"`
	Slug       string           `json:"slug,omitempty"`
	Summary    string           `json:"summary,omitempty"`
	Screens    []Screen         `json:"screens,omitzero"`
	Flows      []Flow           `json:"flows,omitzero"`
	Components []Recipe         `json:"components,omitzero"`
	Blocked    *gungnir.Blocked `json:"blocked,omitempty"`
	Notes      []string         `json:"notes,omitzero"`
}

// Screen is one screen of the product. ID names its prototype page.
type Screen struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Address           string    `json:"address"` // a path of the app that shows the screen (spec §4.2)
	Purpose           string    `json:"purpose"`
	Layout            string    `json:"layout"`
	Sections          []Section `json:"sections"`
	BaseComponents    []string  `json:"base_components"`    // of BaseComponents
	ProductComponents []string  `json:"product_components"` // the names of recipes of the design
	// Prototype is the body of the screen's static page, as XHTML. Odin checks it, and writes the page around it.
	Prototype string `json:"prototype"`
	// States are the failures the specification names that the screen shows as it loads, at most MaxStates.
	States []State `json:"states,omitzero"`
}

// MaxStates is the most failure states a screen holds.
const MaxStates = 2

// State is a failure that a screen shows as it loads, called for by the specification. Requirement quotes the
// words of the specification that call for it, and Prototype is the body of its own static page, as XHTML.
type State struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Requirement string `json:"requirement"`
	Prototype   string `json:"prototype"`
}

// Section is a part of a screen's layout.
type Section struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// Flow is one step between two screens, by their ids.
type Flow struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Action string `json:"action"`
}

// Recipe is one of the product's own components: for each part and state, the tokens it uses (spec §4.2).
type Recipe struct {
	Name    string       `json:"name"`
	Purpose string       `json:"purpose"`
	Parts   []RecipePart `json:"parts"`
}

// RecipePart is the rule of one part of a component in one state. The part "root" is the component itself. Tokens
// holds what the design system decides (colour, font, size, spacing, radius, shadow, motion), each as tokens only;
// Layout holds how the part is laid out, which no token says.
type RecipePart struct {
	Part   string       `json:"part"`
	State  string       `json:"state"`
	Tokens []TokenStyle `json:"tokens"`
	Layout []Layout     `json:"layout"`
}

// TokenStyle sets a CSS property to one or more custom properties of the token contract, in order.
type TokenStyle struct {
	Property string   `json:"property"`
	Tokens   []string `json:"tokens"`
}

// Layout sets a CSS layout property to a value that holds no colour, font, token or resource.
type Layout struct {
	Property string `json:"property"`
	Value    string `json:"value"`
}

// BaseComponents are the components every UI realm builds from the token contract (spec §9.4). A product
// component takes another name.
func BaseComponents() []string {
	return []string{"button", "link", "field", "card", "message", "navigation", "image", "icon"}
}

// The token families of the contract (brand tools spec §5.5), as the custom properties tokens.css sets. The logo's
// colours (--color-brand-n) are for the logo only, so no family holds them.
var tokenFamilies = map[string]*regexp.Regexp{
	"colour":       regexp.MustCompile(`^--color-(bg|surface|border|text|muted|accent|accent-text|on-accent|ok|warn|crit)$`),
	"font":         regexp.MustCompile(`^--font-(wordmark|display|heading|body|ui)$`),
	"weight":       regexp.MustCompile(`^--weight-(wordmark|display|heading|body|ui)(-strong)?$`),
	"text size":    regexp.MustCompile(`^--text-(small|body|h3|h2|h1|display)$`),
	"line height":  regexp.MustCompile(`^--leading-(body|heading|display)$`),
	"space":        regexp.MustCompile(`^--space-[1-9][0-9]?$`),
	"radius":       regexp.MustCompile(`^--radius-(sm|md|lg|button)$`),
	"shadow":       regexp.MustCompile(`^--shadow-(card|overlay)$`),
	"duration":     regexp.MustCompile(`^--motion-duration$`),
	"easing":       regexp.MustCompile(`^--motion-easing$`),
	"target size":  regexp.MustCompile(`^--target$`),
	"focus width":  regexp.MustCompile(`^--focus-width$`),
	"focus offset": regexp.MustCompile(`^--focus-offset$`),
	"focus colour": regexp.MustCompile(`^--focus-color$`),
}

// styleProperties maps each property of a TokenStyle to the families it takes and the most tokens it takes.
var styleProperties = map[string]struct {
	families []string
	most     int
}{
	"color":                      {[]string{"colour"}, 1},
	"background-color":           {[]string{"colour"}, 1},
	"border-color":               {[]string{"colour"}, 1},
	"outline-color":              {[]string{"colour", "focus colour"}, 1},
	"fill":                       {[]string{"colour"}, 1},
	"stroke":                     {[]string{"colour"}, 1},
	"font-family":                {[]string{"font"}, 1},
	"font-weight":                {[]string{"weight"}, 1},
	"font-size":                  {[]string{"text size"}, 1},
	"line-height":                {[]string{"line height"}, 1},
	"padding":                    {[]string{"space"}, 4},
	"padding-block":              {[]string{"space"}, 2},
	"padding-inline":             {[]string{"space"}, 2},
	"margin":                     {[]string{"space"}, 4},
	"margin-block":               {[]string{"space"}, 2},
	"gap":                        {[]string{"space"}, 2},
	"row-gap":                    {[]string{"space"}, 1},
	"column-gap":                 {[]string{"space"}, 1},
	"border-radius":              {[]string{"radius"}, 4},
	"box-shadow":                 {[]string{"shadow"}, 1},
	"transition-duration":        {[]string{"duration"}, 1},
	"transition-timing-function": {[]string{"easing"}, 1},
	"min-height":                 {[]string{"target size"}, 1},
	"min-width":                  {[]string{"target size"}, 1},
	"outline-width":              {[]string{"focus width"}, 1},
	"outline-offset":             {[]string{"focus offset"}, 1},
}

// layoutFunction finds each function a layout value calls.
var layoutFunction = regexp.MustCompile(`([a-z-]*)\(`)

var layoutFunctions = []string{"repeat", "minmax", "calc", "min", "max", "clamp", "fit-content", ""}

// Check refuses what the JSON Schema cannot say: a screen id, a component name or a part and state used twice, a
// base component made again, a flow or a screen that names what the design lacks, a style that is not made of tokens
// of the contract in the right family, and a layout value that calls a function it may not. Every problem is listed.
// A blocked design is not checked: it designs nothing.
func (u *UI) Check() error {
	if u.Blocked != nil {
		return nil
	}
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	components := checkRecipes(u.Components, add)
	screens := map[string]bool{}
	for i, s := range u.Screens {
		if screens[s.ID] {
			add("/screens/%d/id: the screen id %s is used twice", i, s.ID)
		}
		screens[s.ID] = true
		for _, name := range s.ProductComponents {
			if !components[name] {
				add("/screens/%d/product_components: screen %s uses %s, which no recipe describes", i, s.ID, name)
			}
		}
	}
	addresses := map[string]bool{}
	for i, s := range u.Screens {
		at := fmt.Sprintf("/screens/%d", i)
		if why := addressRefusal(s.Address); why != "" {
			add("%s/address: %s", at, why)
		} else if addresses[s.Address] {
			add("%s/address: the address %s is used twice", at, s.Address)
		}
		addresses[s.Address] = true
		states := map[string]bool{}
		for j, st := range s.States {
			if states[st.ID] {
				add("%s/states/%d/id: the state %s of the screen %s is used twice", at, j, st.ID, s.ID)
			}
			states[st.ID] = true
		}
	}
	for i, f := range u.Flows {
		for _, id := range []string{f.From, f.To} {
			if !screens[id] {
				add("/flows/%d: the flow names %s, which is no screen", i, id)
			}
		}
	}
	if len(problems) > 0 {
		return &ValidationError{Contract: ContractUI, Errors: problems[:min(len(problems), maxErrors)]}
	}
	return nil
}

// checkRecipes checks the recipes of a design, as ygg.ui/v1 and ygg.ui-recipes/v1 both hold them: a base component
// made again, a component, part and state used twice, a style that is not made of tokens of the contract in the right
// family, and a layout value that calls a function it may not. It adds each problem with add, and returns the names
// of the recipes. The pointers start at /components, the field both documents name it by.
func checkRecipes(recipes []Recipe, add func(string, ...any)) map[string]bool {
	components := map[string]bool{}
	for i, c := range recipes {
		if slices.Contains(BaseComponents(), c.Name) {
			add("/components/%d/name: %s is a base component; a product component takes another name", i, c.Name)
		}
		if components[c.Name] {
			add("/components/%d/name: the component %s is described twice", i, c.Name)
		}
		components[c.Name] = true
		seen := map[string]bool{}
		for j, p := range c.Parts {
			at := fmt.Sprintf("/components/%d/parts/%d", i, j)
			if key := p.Part + " " + p.State; seen[key] {
				add("%s: %s %s is described twice", at, p.Part, p.State)
			} else {
				seen[key] = true
			}
			if len(p.Tokens)+len(p.Layout) == 0 {
				add("%s: %s %s names no token and no layout", at, p.Part, p.State)
			}
			for k, s := range p.Tokens {
				checkStyle(fmt.Sprintf("%s/tokens/%d", at, k), s, add)
			}
			for k, l := range p.Layout {
				// A value is written into a style sheet as it is: a comment or an unpaired bracket would take the
				// rules after it with it.
				if strings.Contains(l.Value, "/*") || strings.Contains(l.Value, "*/") {
					add("%s/layout/%d/value: %q holds a comment", at, k, l.Value)
				}
				if !paired(l.Value) {
					add("%s/layout/%d/value: the brackets do not pair in %q", at, k, l.Value)
				}
				for _, m := range layoutFunction.FindAllStringSubmatch(l.Value, -1) {
					if !slices.Contains(layoutFunctions, m[1]) {
						add("%s/layout/%d/value: %s() is not a layout function; use one of %s", at, k, m[1], strings.Join(layoutFunctions[:len(layoutFunctions)-1], ", "))
					}
				}
			}
		}
	}
	return components
}

// paired reports whether every bracket of s closes one opened before it, and every one opened is closed.
func paired(s string) bool {
	open := 0
	for _, c := range s {
		switch c {
		case '(':
			open++
		case ')':
			if open--; open < 0 {
				return false
			}
		}
	}
	return open == 0
}

// checkStyle checks the tokens of one style against the families its property takes.
func checkStyle(at string, s TokenStyle, add func(string, ...any)) {
	rule, ok := styleProperties[s.Property]
	if !ok {
		add("%s/property: %s takes no token", at, s.Property)
		return
	}
	if len(s.Tokens) > rule.most {
		add("%s/tokens: %s takes at most %d token(s)", at, s.Property, rule.most)
	}
	for _, t := range s.Tokens {
		switch {
		case slices.ContainsFunc(rule.families, func(f string) bool { return tokenFamilies[f].MatchString(t) }):
		case isToken(t):
			add("%s/tokens: %s takes a %s token, not %s", at, s.Property, strings.Join(rule.families, " or "), t)
		default:
			add("%s/tokens: %s is not a token of the contract", at, t)
		}
	}
}

// isToken reports whether t is a custom property of the token contract, of any family.
func isToken(t string) bool {
	for _, re := range tokenFamilies {
		if re.MatchString(t) {
			return true
		}
	}
	return false
}

// addressRefusal says why an address is forbidden, or returns "" for one that is not. The JSON Schema holds the
// character set and the length; this holds what names a path the factory keeps, which it cannot say.
func addressRefusal(a string) string {
	path, _, _ := strings.Cut(a, "?")
	switch {
	case strings.HasPrefix(a, "//"):
		return fmt.Sprintf("%s must not start with //", a)
	case path == "/api" || strings.HasPrefix(path, "/api/"):
		return fmt.Sprintf("%s must not start with /api", a)
	case path == "/styleguide" || path == "/styleguide/":
		return fmt.Sprintf("%s must not be /styleguide", a)
	case slices.Contains(strings.Split(path, "/"), ".."), slices.Contains(strings.Split(path, "/"), "."):
		return fmt.Sprintf("%s holds a dot segment", a)
	}
	return ""
}

// UIRecipes is the recipes session's answer (ygg.ui-recipes/v1, change ui-design-per-screen): one recipe for each
// product component of the outline, from the tokens of the design input. Odin joins them into ygg.ui/v1.
type UIRecipes struct {
	Components []Recipe         `json:"components"`
	Blocked    *gungnir.Blocked `json:"blocked,omitempty"`
	Notes      []string         `json:"notes,omitzero"`
}

// Check holds the rules of the recipes of ygg.ui/v1, the same function. Whether each component of the outline has
// a recipe, and no other has, is Odin's: only it holds the outline. A blocked answer designs nothing.
func (r *UIRecipes) Check() error {
	if r.Blocked != nil {
		return nil
	}
	var problems []string
	checkRecipes(r.Components, func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) })
	if len(problems) > 0 {
		return &ValidationError{Contract: ContractUIRecipes, Errors: problems[:min(len(problems), maxErrors)]}
	}
	return nil
}
