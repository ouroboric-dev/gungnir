package schema

import (
	"fmt"
	"time"

	"github.com/ouroboric-dev/gungnir"
)

// RunView is one run as the graph editor's page shows it (ygg.run-view/v1): the run's top line, the pack it
// pinned, the state of each node and task, what runs now, the gate it waits at and the names with no place. It
// holds no pixel and no word of the page.
// A builder gives an empty list, never nil, for every required list: a nil slice is written as null, which the schema refuses.
type RunView struct {
	Run        RunViewHead       `json:"run"`
	Pack       RunViewPack       `json:"pack"`
	Nodes      []RunViewNode     `json:"nodes"`
	Tasks      []RunViewTask     `json:"tasks"`
	TaskCounts RunViewCounts     `json:"task_counts"`
	Sessions   []RunViewSession  `json:"sessions"`
	Waiting    *RunViewWaiting   `json:"waiting,omitempty"`
	Unplaced   []RunViewUnplaced `json:"unplaced"`
	Ledger     RunViewLedger     `json:"ledger"`
}

// RunViewTime is a time the run counted: Ms up to the run's last line, and Since when it still runs (the page adds
// the time from Since to now).
type RunViewTime struct {
	MS    int64      `json:"ms"`
	Since *time.Time `json:"since,omitempty"`
}

// RunViewHead is the top line of a run. Status is run.json's status; State adds interrupted and unknown; Lock says
// whether a process holds the run's lock.
type RunViewHead struct {
	ID               string        `json:"id"`
	Graph            string        `json:"graph"`
	GraphVersion     string        `json:"graph_version"`
	Mode             string        `json:"mode"`
	Status           string        `json:"status"` // running, stopped, failed, paused or done
	State            string        `json:"state"`  // the statuses, and interrupted and unknown
	Lock             string        `json:"lock"`   // held, free or unknown
	Created          time.Time     `json:"created"`
	Updated          time.Time     `json:"updated"`
	Started          *time.Time    `json:"started,omitempty"`    // the first line of the ledger
	LastEvent        *time.Time    `json:"last_event,omitempty"` // the last line of the ledger
	Time             RunViewTime   `json:"time"`
	WaitingForPerson RunViewTime   `json:"waiting_for_person"`
	StoppedTime      RunViewTime   `json:"stopped_time"`
	Usage            gungnir.Usage `json:"usage"`
	Paused           *RunViewPause `json:"paused,omitempty"`
	Error            string        `json:"error,omitempty"`
	Position         int           `json:"position"`
	Current          *RunViewStep  `json:"current,omitempty"` // the step at Position; absent past the last step
}

// RunViewPause is where and why a run is paused.
type RunViewPause struct {
	Node   string    `json:"node"`
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

// RunViewStep is a step of the walk of the pinned graph.
type RunViewStep struct {
	ID   string `json:"id"`
	Top  string `json:"top"`
	Body string `json:"body,omitempty"`
	Task string `json:"task,omitempty"`
}

// RunViewPack is the pack the run pinned, and whether it is still the same.
type RunViewPack struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Dir     string `json:"dir"`
	State   string `json:"state"` // same, changed, missing or refused
	Error   string `json:"error,omitempty"`
}

// RunViewNode is one node of the graph (or one reviewer of a loop) and what the run did at it.
type RunViewNode struct {
	ID         string         `json:"id"`
	State      string         `json:"state"` // todo, running, done, failed, paused, waiting, skipped or interrupted
	Time       RunViewTime    `json:"time"`
	First      *time.Time     `json:"first,omitempty"`
	Last       *time.Time     `json:"last,omitempty"`
	Runs       []RunViewRun   `json:"runs"`
	Rejections int            `json:"rejections"`
	Returns    int            `json:"returns"`
	Loop       *RunViewLoop   `json:"loop,omitempty"`
	Items      []RunViewItem  `json:"items,omitempty"`
	Shells     []RunViewShell `json:"shells,omitempty"`
}

// RunViewRun is one run of a name: its start, its time and how it ended.
type RunViewRun struct {
	Attempt int         `json:"attempt"` // 0 when the line has none
	Start   time.Time   `json:"start"`
	Time    RunViewTime `json:"time"`
	Result  string      `json:"result"` // finished, failed, retried, stopped, interrupted, running, skipped, approved, rejected, passed, waiting, gave-up or sent-back
	Note    string      `json:"note,omitempty"`
}

// RunViewLoop is a loop's figures, as ygg status gives them.
type RunViewLoop struct {
	Attempt int    `json:"attempt"`
	Limit   int    `json:"limit"`
	Phase   string `json:"phase"` // implement or ladder
	Open    int    `json:"open"`
	Passed  bool   `json:"passed"`
	GaveUp  string `json:"gave_up,omitempty"`
}

// RunViewItem is an item of a fanout.
type RunViewItem struct {
	ID      string       `json:"id"`
	State   string       `json:"state"`
	Attempt int          `json:"attempt"`
	Time    RunViewTime  `json:"time"`
	Runs    []RunViewRun `json:"runs"`
	Note    string       `json:"note,omitempty"`
}

// RunViewShell is a shell of a fanout and the note of its last check.
type RunViewShell struct {
	Name string `json:"name"`
	Note string `json:"note"`
}

// RunViewTask is a task of the run and its copies of the body nodes.
type RunViewTask struct {
	ID     string        `json:"id"`
	Slug   string        `json:"slug"`
	Title  string        `json:"title"`
	Leaf   string        `json:"leaf"`
	Status string        `json:"status"` // a TaskStatus
	Why    string        `json:"why,omitempty"`
	Time   RunViewTime   `json:"time"`
	Step   string        `json:"step,omitempty"`
	Nodes  []RunViewNode `json:"nodes"`
}

// RunViewCounts is the count of the run's tasks.
type RunViewCounts struct {
	Total   int `json:"total"`
	Todo    int `json:"todo"`
	Doing   int `json:"doing"`
	Done    int `json:"done"`
	Blocked int `json:"blocked"`
}

// RunViewSession is a session that runs now.
type RunViewSession struct {
	Name    string              `json:"name"`
	Box     string              `json:"box"`
	Task    string              `json:"task,omitempty"`
	Item    string              `json:"item,omitempty"`
	Role    string              `json:"role"`
	Attempt int                 `json:"attempt"`
	Since   time.Time           `json:"since"`
	Loop    *RunViewSessionLoop `json:"loop,omitempty"`
}

// RunViewSessionLoop is the loop attempt that a session runs in.
type RunViewSessionLoop struct {
	Attempt int       `json:"attempt"`
	Limit   int       `json:"limit"`
	Since   time.Time `json:"since"`
}

// RunViewWaiting is the gate the run waits at.
type RunViewWaiting struct {
	Node  string    `json:"node"`
	Box   string    `json:"box"`
	Task  string    `json:"task,omitempty"`
	Gate  string    `json:"gate"`
	Since time.Time `json:"since"`
	File  string    `json:"file"`
	Text  string    `json:"text,omitempty"`
	Error string    `json:"error,omitempty"`
}

// RunViewUnplaced is a name of the ledger that the graph places nowhere, with its first lines.
type RunViewUnplaced struct {
	Name  string        `json:"name"`
	Count int           `json:"count"`
	Lines []RunViewLine `json:"lines"` // the first 50
}

// RunViewLine is one line of the ledger, by number, event and time.
type RunViewLine struct {
	Seq   int       `json:"seq"`
	Event string    `json:"event"`
	Time  time.Time `json:"time"`
}

// RunViewLedger says what the model read of the ledger.
type RunViewLedger struct {
	Lines           int `json:"lines"`
	Unreadable      int `json:"unreadable"`
	FirstUnreadable int `json:"first_unreadable,omitempty"`
}

// Check applies the rules the JSON Schema cannot say: a stopped run has a gate it waits at and no other has one; a
// pack that is missing or refused has no nodes; a node runs only in a run that runs.
func (v RunView) Check() error {
	state := v.Run.State
	if state == "stopped" && v.Waiting == nil {
		return fmt.Errorf("the run is stopped and the view names no gate it waits at")
	}
	if state != "stopped" && v.Waiting != nil {
		return fmt.Errorf("the view has a waiting gate and the run's state is %q, not stopped", state)
	}
	if (v.Pack.State == "missing" || v.Pack.State == "refused") && len(v.Nodes) > 0 {
		return fmt.Errorf("the pack is %s and the view has nodes", v.Pack.State)
	}
	if state != "running" && state != "unknown" {
		running := func(id, s string) error {
			if s == "running" {
				return fmt.Errorf("node %q is running and the run's state is %q", id, state)
			}
			return nil
		}
		var all []RunViewNode
		all = append(all, v.Nodes...)
		for _, t := range v.Tasks {
			all = append(all, t.Nodes...)
		}
		for _, n := range all {
			if err := running(n.ID, n.State); err != nil {
				return err
			}
			for _, it := range n.Items {
				if err := running(it.ID, it.State); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// RunList is the runs of one project (ygg.run-list/v1).
// A builder gives an empty list, never nil, for every required list: a nil slice is written as null, which the schema refuses.
type RunList struct {
	Project string         `json:"project"` // the project's folder, absolute
	Runs    []RunListEntry `json:"runs"`
}

// RunListEntry is a run folder: the run's fields, or Error for a folder the list cannot read. Every field but ID and Error
// is a pointer, so that an empty string or a false Live is still written: the schema requires each of them in an
// entry that is a run.
type RunListEntry struct {
	ID           string     `json:"id"`
	Graph        *string    `json:"graph,omitempty"`
	GraphVersion *string    `json:"graph_version,omitempty"`
	Status       *string    `json:"status,omitempty"`
	State        *string    `json:"state,omitempty"`
	Created      *time.Time `json:"created,omitempty"`
	Updated      *time.Time `json:"updated,omitempty"`
	Live         *bool      `json:"live,omitempty"`
	Error        string     `json:"error,omitempty"`
}
