package schema

import (
	"fmt"

	"github.com/ouroboric-dev/gungnir"
)

// UIScreen is one screen session's answer (ygg.ui-screen/v1, change ui-design-per-screen): what the outline leaves
// to the session. It holds no name, address, purpose, flow or recipe, because the outline and the recipes are
// given and fixed; the strict decoding refuses them. Odin joins the parts into ygg.ui/v1 in the outline's order.
// With Blocked set, the content fields may be empty, and the node stops for a person.
type UIScreen struct {
	ID                string           `json:"id,omitempty"` // the id of the screen of the outline
	Layout            string           `json:"layout,omitempty"`
	Sections          []Section        `json:"sections,omitzero"`
	BaseComponents    []string         `json:"base_components,omitzero"`
	ProductComponents []string         `json:"product_components,omitzero"`
	Prototype         string           `json:"prototype,omitempty"`
	States            []ScreenState    `json:"states,omitzero"` // the prototype of each state of the outline's screen, of any kind
	Blocked           *gungnir.Blocked `json:"blocked,omitempty"`
	Notes             []string         `json:"notes,omitzero"`
}

// ScreenState is the prototype of one state, by the id the outline gave it. Its kind is the outline's.
type ScreenState struct {
	ID        string `json:"id"`
	Prototype string `json:"prototype"`
}

// Check refuses a state id used twice, which the JSON Schema cannot say. Whether the ids are the ones of the
// outline, and whether the components are in it, is the join's: only Odin holds the outline.
func (s *UIScreen) Check() error {
	if s.Blocked != nil {
		return nil
	}
	var problems []string
	seen := map[string]bool{}
	for i, st := range s.States {
		if seen[st.ID] {
			problems = append(problems, fmt.Sprintf("/states/%d/id: the state %s is used twice", i, st.ID))
		}
		seen[st.ID] = true
	}
	if len(problems) > 0 {
		return &ValidationError{Contract: ContractUIScreen, Errors: problems}
	}
	return nil
}
