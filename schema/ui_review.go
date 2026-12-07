package schema

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir"
)

// UIReview is one review session's answer (ygg.ui-review/v1, change ui-design-quality): whether one screen of a UI
// design passes or is held, judged from its pictures. On a hold Odin asks the screen's session again with the
// findings and the keep list; a pass sends nothing back. With Blocked set, the content fields may be empty: the
// review did not run.
type UIReview struct {
	Screen   string            `json:"screen,omitempty"`   // the id of the screen of the outline
	Decision string            `json:"decision,omitempty"` // ReviewPass or ReviewHold
	Findings []UIReviewFinding `json:"findings,omitzero"`  // at most MaxReviewFindings; at least one on a hold, none on a pass
	Keep     []string          `json:"keep,omitzero"`      // what the next answer must not lose, one sentence each
	Blocked  *gungnir.Blocked  `json:"blocked,omitempty"`
	Notes    []string          `json:"notes,omitzero"` // what is no finding, such as words the specification fixes
}

// UIReviewFinding is one thing a person can see in a picture of the screen: where it is seen, what to change and
// how to see that the change is done.
type UIReviewFinding struct {
	Widths []int  `json:"widths"` // the widths of the pictures that show it: ReviewWidths(), one or both, each once
	Mode   string `json:"mode"`   // ModeLight or ModeDark
	State  string `json:"state"`  // the id of the state whose picture shows it; "" is the screen itself
	Seen   string `json:"seen"`
	Change string `json:"change"`
	Verify string `json:"verify"`
}

// The decisions of a review.
const (
	ReviewPass = "pass" // the screen goes on as it is
	ReviewHold = "hold" // the screen's session is asked again with the findings
)

// The colour modes a screen is drawn in.
const (
	ModeLight = "light"
	ModeDark  = "dark"
)

// MaxReviewFindings is the most findings a review holds.
const MaxReviewFindings = 6

// ReviewWidths returns the widths, in pixels, of the pictures a review judges: the phone and the wide window.
func ReviewWidths() []int { return []int{390, 1280} }

// stateID is the pattern of a state id, as the outline's schema has it.
var stateID = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// Check refuses a hold with no finding and a pass with one, which the JSON Schema does not say. It also holds the
// schema's own rules, for a review that is built and not read: no screen, an unknown decision, more than
// MaxReviewFindings findings, a finding with no width, an unknown width or a width twice, an unknown mode, a state
// that is no id, and a blank seen, change or verify. Every problem is listed. A blocked review is not checked.
func (r *UIReview) Check() error {
	if r.Blocked != nil {
		return nil
	}
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if r.Screen == "" {
		add("/screen: the review names no screen")
	}
	switch {
	case r.Decision != ReviewPass && r.Decision != ReviewHold:
		add("/decision: %s is not %s or %s", r.Decision, ReviewPass, ReviewHold)
	case r.Decision == ReviewHold && len(r.Findings) == 0:
		add("/findings: a hold names at least one finding")
	case r.Decision == ReviewPass && len(r.Findings) > 0:
		add("/findings: a pass holds no finding; what is no reason to hold goes in notes")
	}
	if len(r.Findings) > MaxReviewFindings {
		add("/findings: a review holds at most %d findings, and this one holds %d", MaxReviewFindings, len(r.Findings))
	}
	for i, f := range r.Findings {
		at := fmt.Sprintf("/findings/%d", i)
		if len(f.Widths) == 0 {
			add("%s/widths: a finding names the width it is seen at: 390, 1280 or both", at)
		}
		for j, w := range f.Widths {
			switch {
			case !slices.Contains(ReviewWidths(), w):
				add("%s/widths/%d: %d is not a width of the pictures (390 or 1280)", at, j, w)
			case slices.Contains(f.Widths[:j], w):
				add("%s/widths/%d: the width %d is named twice", at, j, w)
			}
		}
		if f.Mode != ModeLight && f.Mode != ModeDark {
			add("%s/mode: %s is not %s or %s", at, f.Mode, ModeLight, ModeDark)
		}
		if f.State != "" && !stateID.MatchString(f.State) {
			add("%s/state: %s is not a state id; the empty string is the screen itself", at, f.State)
		}
		for _, field := range []struct{ name, value, says string }{
			{"seen", f.Seen, "what a person sees in the picture"},
			{"change", f.Change, "what to change"},
			{"verify", f.Verify, "how to see that the change is done"},
		} {
			if strings.Trim(field.value, "\t\n\v\f\r ") == "" {
				add("%s/%s: a finding says %s", at, field.name, field.says)
			}
		}
	}
	if len(problems) > 0 {
		return &ValidationError{Contract: ContractUIReview, Errors: problems[:min(len(problems), maxErrors)]}
	}
	return nil
}
