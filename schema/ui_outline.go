package schema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir"
)

// UIOutline is the outline session's answer (ygg.ui-outline/v1, change ui-design-per-screen): the screens without
// prototypes, the flows, the shell that every prototype repeats, and the names and purposes of the product's own
// components. Odin checks it before any later session of the stage runs, then asks one session for the recipes and
// one for each screen. With Blocked set, the content fields may be empty.
type UIOutline struct {
	Title      string           `json:"title,omitempty"`
	Slug       string           `json:"slug,omitempty"`
	Summary    string           `json:"summary,omitempty"`
	Shell      string           `json:"shell,omitempty"` // the frame and navigation every prototype repeats
	Screens    []OutlineScreen  `json:"screens,omitzero"`
	Flows      []Flow           `json:"flows,omitzero"` // from and to may be #existing-<id>: a screen the project has
	Components []OutlineComp    `json:"components,omitzero"`
	Blocked    *gungnir.Blocked `json:"blocked,omitempty"`
	Notes      []string         `json:"notes,omitzero"`
}

// OutlineScreen is a screen as the outline gives it: the fields that the screen's session may not change.
type OutlineScreen struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Address    string         `json:"address"`
	Purpose    string         `json:"purpose"`
	Components []string       `json:"components"`      // the product components it uses, by name
	States     []OutlineState `json:"states,omitzero"` // at most MaxStates
}

// OutlineState is a failure state without its prototype.
type OutlineState struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Requirement string `json:"requirement"`
}

// OutlineComp is a product component with no recipe yet: its name and what it is for.
type OutlineComp struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
}

// ExistingPrefix starts the name a flow gives to a screen the project already has: #existing-<id>.
const ExistingPrefix = "#existing-"

// Check refuses what the JSON Schema cannot say, and what the join could not fix later: a screen id or address
// used twice, an address of a path the factory keeps, a flow to a screen the outline lacks, a state id used twice,
// a component listed twice, a base component made again, and a component a screen uses that the outline does not
// list. Every problem is listed. A blocked outline is not checked: it designs nothing.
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
		for _, name := range s.Components {
			if !components[name] {
				add("%s/components: screen %s uses %s, which the outline's components do not list", at, s.ID, name)
			}
		}
		states := map[string]bool{}
		for j, st := range s.States {
			if states[st.ID] {
				add("%s/states/%d/id: the state %s of the screen %s is used twice", at, j, st.ID, s.ID)
			}
			states[st.ID] = true
		}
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
