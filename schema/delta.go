package schema

import (
	"fmt"
	"path"
	"strings"

	"github.com/ouroboric-dev/gungnir"
)

// The kinds of a Requirement.
const (
	RequirementAdded    = "added"
	RequirementModified = "modified"
	RequirementRemoved  = "removed"
)

// Requirement is one line of a delta: a requirement the change adds, modifies or removes. Text is how it will read
// (added, modified), Was how it reads now (modified, removed) and Why the reason it goes (removed); the schema holds
// which kind has which.
type Requirement struct {
	ID    string `json:"id"` // R1, R2, ...; unique in a delta
	Kind  string `json:"kind"`
	Where string `json:"where"`
	Text  string `json:"text,omitempty"`
	Was   string `json:"was,omitempty"`
	Why   string `json:"why,omitempty"`
}

// Delta is the change-spec step's answer (ygg.delta/v1): the requirements a change adds, modifies and removes, and
// the leaves it touches. With Blocked set, Requirements and Leaves may be empty.
type Delta struct {
	Title        string           `json:"title,omitempty"`
	Requirements []Requirement    `json:"requirements,omitzero"`
	Leaves       []string         `json:"leaves,omitzero"`
	Blocked      *gungnir.Blocked `json:"blocked,omitempty"`
	Notes        []string         `json:"notes,omitzero"`
}

// Check refuses a delta that repeats a requirement id or a leaf, or names a leaf that is not a relative path
// inside the project, which the JSON Schema cannot say.
func (d Delta) Check() error {
	seen := map[string]bool{}
	for _, r := range d.Requirements {
		if seen[r.ID] {
			return fmt.Errorf("the requirement id %s is used twice", r.ID)
		}
		seen[r.ID] = true
	}
	if err := uniqueLeaves(d.Leaves); err != nil {
		return err
	}
	for _, l := range d.Leaves {
		if path.IsAbs(l) || l == "." || l == ".." || strings.HasPrefix(l, "../") || strings.Contains(l, "/../") || strings.HasSuffix(l, "/..") {
			return fmt.Errorf("the leaf %s must be a relative path with no \"..\", and not \".\"", l)
		}
	}
	return nil
}
