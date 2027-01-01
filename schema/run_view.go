package schema

import (
	"fmt"
	"slices"
	"time"

	"github.com/ouroboric-dev/gungnir"
)

// RunView is one run as the graph editor's page shows it (ygg.run-view/v1): the run's top line, the pack it
// pinned, the state of each node and task, what runs now, the gate it waits at and the names with no place. It
// holds no pixel and no word of the page.
// A builder gives an empty list, never nil, for every required list: a nil slice is written as null, which the schema refuses.
type RunView struct {
	Run        RunViewHead           `json:"run"`
	Pack       RunViewPack           `json:"pack"`
	Nodes      []RunViewNode         `json:"nodes"`
	Tasks      []RunViewTask         `json:"tasks"`
	TaskCounts RunViewCounts         `json:"task_counts"`
	Sessions   []RunViewSession      `json:"sessions"`
	Waiting    *RunViewWaiting       `json:"waiting,omitempty"`
	Answers    []RunViewAnswer       `json:"answers,omitempty"` // what an approve or reject answered through the graph editor printed; absent when none was
	Parts      []RunViewPart         `json:"parts,omitempty"`   // the parts of the plan in their order; absent when the run has none
	Unplaced   []RunViewUnplaced     `json:"unplaced"`
	Steps      map[string]StepChoice `json:"steps,omitempty"` // by the step's name; absent for a run that recorded roles only
	Ledger     RunViewLedger         `json:"ledger"`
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
	Usage      *RunViewUsage  `json:"usage,omitempty"`
}

// RunViewRun is one run of a name: its start, its time and how it ended.
type RunViewRun struct {
	Attempt int           `json:"attempt"` // 0 when the line has none
	Start   time.Time     `json:"start"`
	Time    RunViewTime   `json:"time"`
	Result  string        `json:"result"` // finished, failed, retried, stopped, interrupted, running, skipped, approved, rejected, passed, waiting, gave-up or sent-back
	Note    string        `json:"note,omitempty"`
	Usage   *RunViewUsage `json:"usage,omitempty"` // what the sessions of this run used; absent when none ran
}

// RunViewUsage is what the sessions placed at a run, node, item or task used: Gungnir's Usage, with the count of
// those sessions and of the ones a local model ran (which bill nothing). Odin omits it where no session is placed.
type RunViewUsage struct {
	gungnir.Usage
	Sessions      int `json:"sessions"`
	LocalSessions int `json:"local_sessions,omitempty"`
}

// RunViewLoop is a loop's figures, as ygg view status gives them.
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
	ID      string        `json:"id"`
	State   string        `json:"state"`
	Attempt int           `json:"attempt"`
	Time    RunViewTime   `json:"time"`
	Runs    []RunViewRun  `json:"runs"`
	Note    string        `json:"note,omitempty"`
	Usage   *RunViewUsage `json:"usage,omitempty"`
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
	Usage  *RunViewUsage `json:"usage,omitempty"`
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
	Node  string     `json:"node"`
	Box   string     `json:"box"`
	Task  string     `json:"task,omitempty"`
	Gate  string     `json:"gate"`
	Since time.Time  `json:"since"`
	Until *time.Time `json:"until,omitempty"` // until when a process waits for the answer; absent when none does
	File  string     `json:"file"`
	Text  string     `json:"text,omitempty"`
	Error string     `json:"error,omitempty"`
	Seen  string     `json:"seen,omitempty"` // the stop's code, which an approve or reject sends back
}

// RunViewAnswer is the last answer given to a gate through the graph editor's approve or reject route: the words its
// process printed, cleaned and cut to a few lines. State is running while the process still holds the run, else ended.
type RunViewAnswer struct {
	Gate  string     `json:"gate"`
	Verb  string     `json:"verb"`  // approve or reject
	State string     `json:"state"` // running or ended
	Since *time.Time `json:"since,omitempty"`
	Text  string     `json:"text,omitempty"`
}

// PartState says how far a part of the plan is (change changes-across-repositories, R14).
type PartState string

const (
	PartTodo      PartState = "todo"
	PartWaiting   PartState = "waiting" // the run stands at part-done before this part
	PartBuilding  PartState = "building"
	PartDelivered PartState = "delivered"
	PartMerged    PartState = "merged"
)

// RunViewPart is a part of the plan. Lines are the lines of the gate for a part that waits, whole, so that a command
// in one can be copied. MergeFirst names the parts on whose landed commit this one was built: their pull requests are
// to be merged before its own.
type RunViewPart struct {
	Repository string    `json:"repository"`
	State      PartState `json:"state"`
	Lines      []string  `json:"lines,omitempty"`
	MergeFirst []string  `json:"merge_first,omitempty"`
}

// checkParts refuses a repository that comes twice, a part that waits with no line, lines on a part that does not, and
// a merge_first that names the part itself or no part.
func checkParts(parts []RunViewPart) error {
	seen := map[string]bool{}
	for _, p := range parts {
		if seen[p.Repository] {
			return fmt.Errorf("the part %q comes twice", p.Repository)
		}
		seen[p.Repository] = true
		if p.State == PartWaiting && len(p.Lines) == 0 {
			return fmt.Errorf("the part %q waits and has no line that says for what", p.Repository)
		}
		if p.State != PartWaiting && len(p.Lines) > 0 {
			return fmt.Errorf("the part %q has lines of the gate and is %s, not waiting", p.Repository, p.State)
		}
	}
	for _, p := range parts {
		for _, first := range p.MergeFirst {
			if first == p.Repository {
				return fmt.Errorf("the part %q is to be merged after itself", p.Repository)
			}
			if !seen[first] {
				return fmt.Errorf("the part %q is to be merged after %q, which is no part", p.Repository, first)
			}
		}
	}
	return nil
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
// pack that is missing or refused has no nodes; a node runs only in a run that runs; no usage holds a negative figure;
// the parts hold together (checkParts), and one waits only in a stopped run.
func (v RunView) Check() error {
	if err := checkParts(v.Parts); err != nil {
		return err
	}
	if err := v.checkUsage(); err != nil {
		return err
	}
	state := v.Run.State
	if state == "stopped" && v.Waiting == nil {
		return fmt.Errorf("the run is stopped and the view names no gate it waits at")
	}
	if state != "stopped" && v.Waiting != nil {
		return fmt.Errorf("the view has a waiting gate and the run's state is %q, not stopped", state)
	}
	if i := slices.IndexFunc(v.Parts, func(p RunViewPart) bool { return p.State == PartWaiting }); i >= 0 && state != "stopped" {
		return fmt.Errorf("the part %q waits and the run's state is %q, not stopped", v.Parts[i].Repository, state)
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

func (u *RunViewUsage) check(where string) error {
	if u == nil {
		return nil
	}
	for name, neg := range map[string]bool{
		"in_tok": u.InTok < 0, "out_tok": u.OutTok < 0, "cache_tok": u.CacheTok < 0, "turns": u.Turns < 0,
		"compactions": u.Compactions < 0, "cost_usd": u.CostUSD < 0, "billed_usd": u.BilledUSD < 0,
		"sessions": u.Sessions < 0, "local_sessions": u.LocalSessions < 0,
	} {
		if neg {
			return fmt.Errorf("%s has a negative usage %s", where, name)
		}
	}
	return nil
}

func (v RunView) checkUsage() error {
	node := func(where string, n RunViewNode) error {
		if err := n.Usage.check(where + " node " + n.ID); err != nil {
			return err
		}
		for _, r := range n.Runs {
			if err := r.Usage.check(where + " node " + n.ID + " run"); err != nil {
				return err
			}
		}
		for _, it := range n.Items {
			if err := it.Usage.check(where + " item " + it.ID); err != nil {
				return err
			}
			for _, r := range it.Runs {
				if err := r.Usage.check(where + " item " + it.ID + " run"); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, n := range v.Nodes {
		if err := node("the view's", n); err != nil {
			return err
		}
	}
	for _, t := range v.Tasks {
		if err := t.Usage.check("task " + t.ID); err != nil {
			return err
		}
		for _, n := range t.Nodes {
			if err := node("task "+t.ID, n); err != nil {
				return err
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
	Product      *string    `json:"product,omitempty"` // optional, a run only: the product, leaf and brief the index holds
	Leaf         *string    `json:"leaf,omitempty"`
	Brief        *string    `json:"brief,omitempty"`
	Reference    *string    `json:"reference,omitempty"`
	Title        *string    `json:"title,omitempty"`
	Name         *string    `json:"name,omitempty"`
	CostUSD      *float64   `json:"cost_usd,omitempty"`    // optional, a run only: the run's cost, when known
	Undelivered  *string    `json:"undelivered,omitempty"` // optional, a run only: the command that delivers the run, when it is done and not delivered
	Error        string     `json:"error,omitempty"`
}
