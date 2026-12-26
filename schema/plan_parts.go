package schema

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
)

// Part is the tasks of one repository in a plan (change changes-across-repositories, R2). They are merged together. A
// plan names a repository once, as the layer of its tasks.
type Part struct {
	Repository string `json:"repository"`
	Alone      string `json:"alone"` // why it is safe to merge when no other part follows
	Needs      []Need `json:"needs"`
}

// Need is another part of the plan that a part relies on. With Live, that part has to be live, and not only merged.
type Need struct {
	Repository string   `json:"repository"`
	Reason     string   `json:"reason"`
	Files      []string `json:"files,omitzero"` // paths in that repository, at most MaxNeedFiles
	Live       string   `json:"live,omitempty"` // what has to be live, and why
}

// MaxNeedFiles is the most files one need lists.
const MaxNeedFiles = 20

// Check refuses parts that do not hold together (CheckParts). Decode calls it. ygg-submit judges by the schema alone, so
// a session learns of these faults from Odin, after it ended; the descriptions of the schema say the rules before that.
func (p Plan) Check() error { return CheckParts(p) }

// CheckParts refuses, in a plan with parts: a repository that comes twice, a part with no task, a task whose
// repository has no part, a need of the part itself or of no part, a file that is no plain path in its repository or is
// git's by its name, a ring of needs, and a task that depends on a task of another part which its own part does not
// need. The error tells every fault, one on a line, with the part and what to change, since a planner repairs its plan
// once; the ring and the dependencies are looked at only when the parts and their needs are sound. A plan with no parts
// passes, and so does a blocked one, whose content nobody reads. Whether the plan must have parts depends on its graph,
// and is Odin's check.
func CheckParts(p Plan) error {
	if len(p.Parts) == 0 || p.Blocked != nil {
		return nil
	}
	var faults []error
	add := func(format string, a ...any) { faults = append(faults, fmt.Errorf(format, a...)) }
	parts := map[string]Part{}
	for _, part := range p.Parts {
		if _, twice := parts[part.Repository]; twice {
			add("the part %q comes twice: a plan has one part for each repository, so join them", part.Repository)
			continue
		}
		parts[part.Repository] = part
	}
	tasks := map[string]PlanTask{}
	worked := map[string]bool{}
	for _, t := range p.Tasks {
		if _, ok := parts[t.Layer]; !ok && !worked[t.Layer] {
			add("the repository %q of the task %s has no part: add one", t.Layer, t.ID)
		}
		tasks[t.ID], worked[t.Layer] = t, true
	}
	for _, part := range p.Parts {
		if !worked[part.Repository] {
			add("the part %q has no task: leave the part out", part.Repository)
		}
		for _, n := range part.Needs {
			for _, fault := range needFaults(n, part.Repository, parts) {
				add("the part %q %s", part.Repository, fault)
			}
		}
	}
	if len(faults) > 0 {
		return errors.Join(faults...)
	}
	if ring := needsRing(p.Parts, parts); ring != nil {
		add("the part %s: no order of merges meets that, so the change is two requests: answer with blocked, and say so in its reason", strings.Join(ring, " needs "))
	}
	for _, t := range p.Tasks {
		for _, id := range t.DependsOn {
			first, ok := tasks[id]
			if !ok || first.Layer == t.Layer || parts[t.Layer].needs(first.Layer) {
				continue // an id that is no task is readiness's to refuse
			}
			add("the part %q has no need of the part %q, but its task %s depends on %s there: add %q to its needs, or drop the dependency",
				t.Layer, first.Layer, t.ID, id, first.Layer)
		}
	}
	return errors.Join(faults...)
}

func (p Part) needs(repository string) bool {
	return slices.ContainsFunc(p.Needs, func(n Need) bool { return n.Repository == repository })
}

// needFaults lists what is wrong with one need of the part of repository; each goes on from the part's name.
func needFaults(n Need, repository string, parts map[string]Part) []string {
	var faults []string
	add := func(format string, a ...any) { faults = append(faults, fmt.Sprintf(format, a...)) }
	if n.Repository == repository {
		add("needs itself: take that need out")
	} else if _, ok := parts[n.Repository]; !ok {
		add("needs %q, which has no part in the plan: take that need out, or add that part and its tasks", n.Repository)
	}
	if len(n.Files) > MaxNeedFiles {
		add("needs %d files of %q: name at most %d", len(n.Files), n.Repository, MaxNeedFiles)
	}
	for _, f := range n.Files {
		switch {
		case gitFile(f):
			add("needs the file %q of %q, which starts with \".git\": no need names such a file (.github and .gitmodules are such files too), so take it out", f, n.Repository)
		case !needFile(f):
			add("needs the file %q of %q: give a plain path from the top of that repository, with no \"..\", no \"/\" at either end and no \"\\\"", f, n.Repository)
		}
	}
	return faults
}

// needFile reports whether f is a file below the top of its repository, in its one shortest form. Odin prints it, and
// asks git for it. The pattern of the schema refuses the part of this that a pattern can say simply.
func needFile(f string) bool {
	return f != "." && f != ".." && !path.IsAbs(f) && !strings.HasPrefix(f, "../") && path.Clean(f) == f &&
		!strings.Contains(f, `\`) && !strings.ContainsFunc(f, unicode.IsControl)
}

// gitFile reports whether the path starts with .git, in any case: git's own folder and files, and .github with them.
func gitFile(f string) bool { return strings.HasPrefix(strings.ToLower(f), ".git") }

// needsRing returns the first ring of needs, quoted, with its first part again at the end, or nil.
func needsRing(order []Part, parts map[string]Part) []string {
	done := map[string]bool{}
	var on []string // the parts from the start of the walk to here
	var walk func(repository string) []string
	walk = func(repository string) []string {
		if at := slices.Index(on, repository); at >= 0 {
			ring := []string{}
			for _, r := range append(on[at:len(on):len(on)], repository) {
				ring = append(ring, fmt.Sprintf("%q", r))
			}
			return ring
		}
		if done[repository] {
			return nil
		}
		on = append(on, repository)
		for _, n := range parts[repository].Needs {
			if ring := walk(n.Repository); ring != nil {
				return ring
			}
		}
		on = on[:len(on)-1]
		done[repository] = true
		return nil
	}
	for _, p := range order {
		if ring := walk(p.Repository); ring != nil {
			return ring
		}
	}
	return nil
}
