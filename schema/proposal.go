package schema

import (
	"fmt"

	"github.com/ouroboric-dev/gungnir"
)

// Proposal is the proposal step's answer (ygg.proposal/v1, change change-graph): what a change to an existing
// project is, as a person sees it, and what must stay as it is. Odin renders proposal.md. With Blocked set, the
// content fields may be empty. Decisions and OpenQuestions are the shapes of ygg.design/v1.
type Proposal struct {
	Title         string           `json:"title,omitempty"`
	Slug          string           `json:"slug,omitempty"`
	Why           string           `json:"why,omitempty"`
	Changes       []string         `json:"changes,omitzero"`
	Unchanged     []string         `json:"unchanged,omitzero"`
	Leaves        []string         `json:"leaves,omitzero"`
	Success       []string         `json:"success,omitzero"`
	Risks         []string         `json:"risks,omitzero"`
	Decisions     []Decided        `json:"decisions,omitzero"`
	OpenQuestions []Question       `json:"open_questions,omitzero"`
	Blocked       *gungnir.Blocked `json:"blocked,omitempty"`
	Notes         []string         `json:"notes,omitzero"`
}

// Check refuses a proposal that names a leaf or an open question id twice, which the JSON Schema cannot say.
func (p Proposal) Check() error {
	seen := map[string]bool{}
	for _, q := range p.OpenQuestions {
		if seen[q.ID] {
			return fmt.Errorf("the open question id %s is used twice", q.ID)
		}
		seen[q.ID] = true
	}
	return uniqueLeaves(p.Leaves)
}

// uniqueLeaves refuses a list that holds a leaf twice.
func uniqueLeaves(leaves []string) error {
	seen := map[string]bool{}
	for _, l := range leaves {
		if seen[l] {
			return fmt.Errorf("the leaf %s is used twice", l)
		}
		seen[l] = true
	}
	return nil
}
