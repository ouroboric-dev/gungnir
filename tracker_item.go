package gungnir

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// TrackerStage is where a work item stands in the factory's flow.
type TrackerStage string

const (
	TrackerStageTriage  TrackerStage = "triage"
	TrackerStageReady   TrackerStage = "ready"
	TrackerStageActive  TrackerStage = "active"
	TrackerStageReview  TrackerStage = "review"
	TrackerStageDone    TrackerStage = "done"
	TrackerStageDropped TrackerStage = "dropped"
)

// AllTrackerStages returns a new slice of the six stages in flow order.
func AllTrackerStages() []TrackerStage {
	return []TrackerStage{
		TrackerStageTriage, TrackerStageReady, TrackerStageActive,
		TrackerStageReview, TrackerStageDone, TrackerStageDropped,
	}
}

// TrackerApproval records who approved an item and when.
type TrackerApproval struct {
	By string `json:"by"` // the tracker's account name
	At string `json:"at"` // an RFC 3339 timestamp such as "2026-12-22T10:30:00Z"
}

// TrackerWireItem is a work item as an adapter sends it: it has no stage.
type TrackerWireItem struct {
	Ref       string           `json:"ref"`
	Key       string           `json:"key"`
	Title     string           `json:"title"`
	Body      string           `json:"body"`
	State     string           `json:"state"`
	URL       string           `json:"url,omitempty"`
	Parent    string           `json:"parent,omitempty"`
	DependsOn []string         `json:"depends_on,omitempty"`
	BlockedBy []string         `json:"blocked_by,omitempty"`
	Priority  string           `json:"priority,omitempty"`
	Labels    []string         `json:"labels,omitempty"`
	Type      string           `json:"type,omitempty"`
	Approved  *TrackerApproval `json:"approved,omitempty"`
}

// TrackerItem is a work item with its stage; its JSON is the wire item's fields plus stage.
type TrackerItem struct {
	TrackerWireItem
	Stage TrackerStage `json:"stage"`
}

// Check names the field of the first fault it finds in the item, or returns nil.
func (w TrackerWireItem) Check() error {
	for _, f := range []struct{ name, value string }{
		{"ref", w.Ref}, {"key", w.Key}, {"title", w.Title}, {"state", w.State},
	} {
		if f.value == "" {
			return fmt.Errorf("tracker item: %s is empty", f.name)
		}
	}
	if strings.ContainsAny(w.Title, "\x00\n\r") {
		return fmt.Errorf("tracker item: title holds a NUL, a line feed or a carriage return")
	}
	if slices.Contains(w.DependsOn, "") {
		return fmt.Errorf("tracker item: depends_on holds an empty element")
	}
	if slices.Contains(w.BlockedBy, "") {
		return fmt.Errorf("tracker item: blocked_by holds an empty element")
	}
	if slices.Contains(w.Labels, "") {
		return fmt.Errorf("tracker item: labels holds an empty element")
	}
	if a := w.Approved; a != nil {
		if a.By == "" {
			return fmt.Errorf("tracker item: approved.by is empty")
		}
		if _, err := time.Parse(time.RFC3339, a.At); err != nil {
			return fmt.Errorf("tracker item: approved.at %q is not an RFC 3339 timestamp", a.At)
		}
	}
	return nil
}

// Check runs the wire item's checks, then refuses a stage outside AllTrackerStages.
func (i TrackerItem) Check() error {
	if err := i.TrackerWireItem.Check(); err != nil {
		return err
	}
	if !slices.Contains(AllTrackerStages(), i.Stage) {
		return fmt.Errorf("tracker item: stage %q is not one of the stages", string(i.Stage))
	}
	return nil
}

// TrackerRevision returns "sha256:" and the hex SHA-256 of the title, a NUL byte and the body, as given.
func TrackerRevision(title, body string) string {
	h := sha256.New()
	h.Write([]byte(title))
	h.Write([]byte{0})
	h.Write([]byte(body))
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Revision returns TrackerRevision of the item's title and body.
func (i TrackerItem) Revision() string {
	return TrackerRevision(i.Title, i.Body)
}
