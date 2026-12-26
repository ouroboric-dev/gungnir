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

// Check refuses parts that do not hold together (CheckParts). Decode calls it, so a session learns of it when it
// submits its plan.
func (p Plan) Check() error { return CheckParts(p) }

// CheckParts refuses, in a plan with parts: a repository that comes twice, a part with no task, a task whose
// repository has no part, a need of the part itself or of no part, a file that is no plain path in its repository, a
// ring of needs, and a task that depends on a task of another part which its own part does not need. The error names the
// part. A plan with no parts passes, and so does a blocked one, whose content nobody reads. Whether the plan must have
// parts depends on its graph, and is Odin's check.
func CheckParts(p Plan) error {
	if len(p.Parts) == 0 || p.Blocked != nil {
		return nil
	}
	parts := map[string]Part{}
	for _, part := range p.Parts {
		if _, twice := parts[part.Repository]; twice {
			return fmt.Errorf("the part %q comes twice: a plan has one part for each repository", part.Repository)
		}
		parts[part.Repository] = part
	}
	tasks := map[string]PlanTask{}
	worked := map[string]bool{}
	for _, t := range p.Tasks {
		if _, ok := parts[t.Layer]; !ok {
			return fmt.Errorf("the repository %q of the task %s has no part", t.Layer, t.ID)
		}
		tasks[t.ID], worked[t.Layer] = t, true
	}
	for _, part := range p.Parts {
		if !worked[part.Repository] {
			return fmt.Errorf("the part %q has no task", part.Repository)
		}
		for _, n := range part.Needs {
			if err := checkNeed(n, part.Repository, parts); err != nil {
				return fmt.Errorf("the part %q %w", part.Repository, err)
			}
		}
	}
	if ring := needsRing(p.Parts, parts); ring != nil {
		return fmt.Errorf("the part %s: no order of merges meets that, so such a change is two requests", strings.Join(ring, " needs "))
	}
	for _, t := range p.Tasks {
		for _, id := range t.DependsOn {
			first, ok := tasks[id]
			if !ok || first.Layer == t.Layer || parts[t.Layer].needs(first.Layer) {
				continue // an id that is no task is readiness's to refuse
			}
			return fmt.Errorf("the part %q has no need of the part %q, but its task %s depends on %s there", t.Layer, first.Layer, t.ID, id)
		}
	}
	return nil
}

func (p Part) needs(repository string) bool {
	return slices.ContainsFunc(p.Needs, func(n Need) bool { return n.Repository == repository })
}

// checkNeed checks one need of the part of repository; its error goes on from the part's name.
func checkNeed(n Need, repository string, parts map[string]Part) error {
	if n.Repository == repository {
		return errors.New("needs itself")
	}
	if _, ok := parts[n.Repository]; !ok {
		return fmt.Errorf("needs %q, which has no part in the plan", n.Repository)
	}
	if len(n.Files) > MaxNeedFiles {
		return fmt.Errorf("needs %d files of %q: at most %d", len(n.Files), n.Repository, MaxNeedFiles)
	}
	for _, f := range n.Files {
		if !needFile(f) {
			return fmt.Errorf("needs the file %q of %q: it must be a plain path from the top of that repository, with no \"..\", and not start with .git", f, n.Repository)
		}
	}
	return nil
}

// needFile reports whether f is a path that a need may name: a file below the top of its repository, in its one
// shortest form, whose name does not start with .git. Odin prints it, and asks git for it.
func needFile(f string) bool {
	return f != "." && f != ".." && !path.IsAbs(f) && !strings.HasPrefix(f, "../") && path.Clean(f) == f &&
		!strings.HasPrefix(strings.ToLower(f), ".git") && !strings.Contains(f, `\`) && !strings.ContainsFunc(f, unicode.IsControl)
}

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
