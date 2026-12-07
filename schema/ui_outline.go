package schema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir"
)

// UIOutline is the outline session's answer (ygg.ui-outline/v1, changes ui-design-per-screen and ui-design-quality):
// the screens without prototypes and the brief of each, the flows, the shells Odin writes around the prototypes, and
// the names and purposes of the product's own components. Odin checks it before any later session of the stage runs,
// then asks one session for the recipes and one for each screen. With Blocked set, the content fields may be empty.
type UIOutline struct {
	Title      string           `json:"title,omitempty"`
	Slug       string           `json:"slug,omitempty"`
	Summary    string           `json:"summary,omitempty"`
	Shells     []Shell          `json:"shells,omitzero"` // the frames Odin writes around the prototypes, at most MaxShells
	Screens    []OutlineScreen  `json:"screens,omitzero"`
	Flows      []Flow           `json:"flows,omitzero"` // from and to may be #existing-<id>: a screen the project has
	Components []OutlineComp    `json:"components,omitzero"`
	Blocked    *gungnir.Blocked `json:"blocked,omitempty"`
	Notes      []string         `json:"notes,omitzero"`
}

// OutlineScreen is a screen as the outline gives it: the fields that the screen's session may not change. FirstRead,
// PrimaryAction and Density are the brief the screen's session designs to.
type OutlineScreen struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Address       string         `json:"address"`
	Purpose       string         `json:"purpose"`
	FirstRead     string         `json:"first_read"`      // what a person must see first, in one sentence
	PrimaryAction string         `json:"primary_action"`  // the one action of the screen, or empty for none
	Density       string         `json:"density"`         // of Densities
	Shell         string         `json:"shell"`           // the shell of the outline's Shells around the prototype, or empty
	Components    []string       `json:"components"`      // the product components it uses, by name
	States        []OutlineState `json:"states,omitzero"` // at most MaxStates failures and MaxDesignStates others
}

// OutlineState is a state without its prototype. Kind is one of StateKinds; only a failure needs a Requirement.
type OutlineState struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Requirement string `json:"requirement,omitempty"`
}

// IsFailure reports whether the state is a failure the specification names.
func (s OutlineState) IsFailure() bool { return s.Kind == StateFailure }

// OutlineComp is a product component with no recipe yet: its name and what it is for.
type OutlineComp struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
}

// ExistingPrefix starts the name a flow gives to a screen the project already has: #existing-<id>.
const ExistingPrefix = "#existing-"

// Check refuses what the JSON Schema cannot say, and what the join could not fix later: a screen id or address
// used twice, an address of a path the factory keeps, a flow to a screen the outline lacks, a component listed twice,
// a base component made again, and a component a screen uses that the outline does not list. It refuses a screen with
// no first_read or with a density that is not of Densities (checkBrief), a screen that names a shell the outline does
// not list, more than MaxShells shells, a shell named twice or with markup a prototype may not hold (checkShells), and
// a state id used twice, a state of no known kind, a failure with no requirement, more than MaxStates failures and
// more than MaxDesignStates states of the other kinds (checkStates).
//
// The rules are also in the JSON Schema where it can say them, so Check alone refuses an outline built in Go. A link
// of a shell goes to a screen of this outline. The classes of a shell are not checked here, since only the design
// input holds them: Odin reads each shell again with CheckShell. Every problem is listed. A blocked outline is not
// checked: it designs nothing.
func (o *UIOutline) Check() error {
	if o.Blocked != nil {
		return nil
	}
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	components := map[string]bool{}
	for i, c := range o.Components {
		if slices.Contains(BaseComponents(), c.Name) {
			add("/components/%d/name: %s is a base component; a product component takes another name", i, c.Name)
		}
		if components[c.Name] {
			add("/components/%d/name: the component %s is listed twice", i, c.Name)
		}
		components[c.Name] = true
	}
	ids := make([]string, len(o.Screens))
	for i, s := range o.Screens {
		ids[i] = s.ID
	}
	shells := checkShells(o.Shells, ids, "outline", add)
	screens := map[string]bool{}
	addresses := map[string]bool{}
	for i, s := range o.Screens {
		at := fmt.Sprintf("/screens/%d", i)
		if screens[s.ID] {
			add("%s/id: the screen id %s is used twice", at, s.ID)
		}
		screens[s.ID] = true
		if why := addressRefusal(s.Address); why != "" {
			add("%s/address: %s", at, why)
		} else if addresses[s.Address] {
			add("%s/address: the address %s is used twice", at, s.Address)
		}
		addresses[s.Address] = true
		checkBrief(at, s.ID, s.FirstRead, s.Density, add)
		if s.Shell != "" && !shells[s.Shell] {
			add("%s/shell: screen %s names the shell %s, which the outline's shells do not list", at, s.ID, s.Shell)
		}
		for _, name := range s.Components {
			if !components[name] {
				add("%s/components: screen %s uses %s, which the outline's components do not list", at, s.ID, name)
			}
		}
		states := make([]stateRule, len(s.States))
		for j, st := range s.States {
			states[j] = stateRule{st.ID, st.Kind, st.Requirement}
		}
		checkStates(at, s.ID, states, add)
	}
	for i, f := range o.Flows {
		for _, id := range []string{f.From, f.To} {
			if !screens[id] && !strings.HasPrefix(id, ExistingPrefix) {
				add("/flows/%d: the flow names %s, which is no screen of the outline", i, id)
			}
		}
	}
	if len(problems) > 0 {
		return &ValidationError{Contract: ContractUIOutline, Errors: problems[:min(len(problems), maxErrors)]}
	}
	return nil
}
