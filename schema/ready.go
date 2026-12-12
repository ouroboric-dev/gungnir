package schema

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Problem is one reason a task is not ready.
type Problem struct{ Task, Text string }

// ReadinessError lists why tasks are not ready (the Definition of Ready, spec §4.2). Its text goes back
// to the planner as input, so it names each problem and is cut short.
type ReadinessError struct{ Problems []Problem }

// MaxReadinessText bounds the error's text: it becomes part of a prompt.
const MaxReadinessText = 6000

func (e *ReadinessError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "the plan has %d problem(s) that keep its tasks from being ready:\n", len(e.Problems))
	for i, p := range e.Problems {
		line := fmt.Sprintf("- %s: %s\n", p.Task, p.Text)
		if b.Len()+len(line) > MaxReadinessText {
			fmt.Fprintf(&b, "- ... and %d more\n", len(e.Problems)-i)
			break
		}
		b.WriteString(line)
	}
	return b.String()
}

// CheckReady applies the Definition of Ready to a plan: every task has acceptance criteria, a named
// test, a layer, a size of S or M (L means split it), a text and a contract within their bounds (the contract, when
// given, an OpenAPI document), and dependencies that are tasks of the plan,
// without a ring; and no two ids are the same node id. leaves, when given, are the paths a layer may
// name. With WithContract, the plan also builds the binding contract (boundProblems). The error is a
// *ReadinessError that lists everything, not the first problem.
func CheckReady(fs []Feature, leaves []string, opts ...ReadyOption) error {
	if len(fs) == 0 {
		return &ReadinessError{Problems: []Problem{{"plan", "has no task"}}}
	}
	var given readyRun
	for _, o := range opts {
		o(&given)
	}
	var ps []Problem
	add := func(f Feature, format string, a ...any) { ps = append(ps, Problem{f.ID, fmt.Sprintf(format, a...)}) }
	byID := map[string]Feature{}
	slugs := map[string]string{}
	for _, f := range fs {
		byID[f.ID] = f
		if other, dup := slugs[f.Slug()]; dup {
			add(f, "id %q and %q are the same node id (%s)", f.ID, other, f.Slug())
		}
		slugs[f.Slug()] = f.ID
	}
	for _, f := range fs {
		if !slices.ContainsFunc(f.Criteria, func(c string) bool { return strings.TrimSpace(c) != "" }) {
			add(f, "no acceptance criteria (a checkbox under \"Acceptance criteria\")")
		}
		if strings.TrimSpace(f.Test) == "" {
			add(f, "no named test: name the file and the test that will prove it")
		}
		switch {
		case f.Layer == "":
			add(f, "no layer: name the leaf that holds the work")
		case leaves != nil && !slices.Contains(leaves, f.Layer):
			add(f, "layer %q is not a leaf of this project (%s)", f.Layer, strings.Join(leaves, ", "))
		}
		switch f.Size {
		case SizeS, SizeM:
		case SizeL:
			add(f, "size L: split it into tasks of size S (under 100 changed lines) or M (100 to 400)")
		case "":
			add(f, "no size: S (under 100 changed lines) or M (100 to 400)")
		default:
			add(f, "size %q is not S, M or L", f.Size)
		}
		if n := len(f.Text); n > MaxTaskText {
			add(f, "its text is %d bytes, over %d: split the task or cut its text", n, MaxTaskText)
		}
		if n := len(f.Contract); n > MaxTaskContract {
			add(f, "its contract is %d bytes, over %d: split the task or cut its contract", n, MaxTaskContract)
		} else if f.Contract != "" {
			if err := checkOpenAPI(f.Contract); err != nil {
				add(f, "its contract is not an OpenAPI document: %v", err)
			}
		}
		for _, d := range f.DependsOn {
			switch _, ok := byID[d]; {
			case d == f.ID:
				add(f, "depends on itself")
			case !ok:
				add(f, "depends on %q, which is not a task of this plan", d)
			}
		}
	}
	if given.contract != nil {
		ps = append(ps, given.contract.problems(fs)...)
	}
	if len(ps) == 0 {
		if _, err := ReadyOrder(fs); err != nil {
			ps = append(ps, Problem{"plan", err.Error()})
		}
	}
	if len(ps) > 0 {
		return &ReadinessError{Problems: ps}
	}
	return nil
}

// ReadyOption gives readiness what the run holds beside the plan. With none, CheckReady reads the plan alone.
type ReadyOption func(*readyRun)

type readyRun struct{ contract *boundContract }

// WithContract gives readiness the run's binding contract (change binding-contract-and-scenarios): ops are its
// operations, as APIContract.Operations returns them, and leaf is the path in the project of the leaf that owns it,
// as a task's layer names it. The plan must then build each operation once, in that leaf, except the API template's
// health route (GET HealthPath), which the leaf has from its template: it counts as built, and no task lists it.
func WithContract(leaf string, ops []APIOperation) ReadyOption {
	return func(r *readyRun) { r.contract = &boundContract{leaf: leaf, ops: ops} }
}

// boundContract is a binding contract as readiness reads it.
type boundContract struct {
	leaf string
	ops  []APIOperation
}

// maxListedOperations is the most operation ids one problem lists: the problem goes back into a prompt.
const maxListedOperations = 30

// problems refuses, of the tasks' operations: one outside the leaf that owns the contract, one a task lists twice,
// one the contract lacks, the health route, and one that another task builds too; and, of the contract, an operation
// that no task builds. A task outside the leaf is refused once, and its operations count as built by no task.
func (c *boundContract) problems(fs []Feature) []Problem {
	var ps []Problem
	byID := map[string]APIOperation{}
	var ids []string
	for _, o := range c.ops {
		byID[o.ID] = o
		ids = append(ids, o.ID)
	}
	known := strings.Join(ids[:min(len(ids), maxListedOperations)], ", ")
	if len(ids) > maxListedOperations {
		known += fmt.Sprintf(" and %d more", len(ids)-maxListedOperations)
	}
	builder := map[string]string{}
	for _, f := range fs {
		if len(f.Operations) == 0 {
			continue
		}
		if f.Layer != c.leaf {
			ps = append(ps, Problem{f.ID, fmt.Sprintf("lists operations, but its layer %s does not own the binding contract: only a task of %s builds operations", f.Layer, c.leaf)})
			continue
		}
		listed := map[string]bool{}
		for _, id := range f.Operations {
			op, ok := byID[id]
			switch {
			case listed[id]:
				ps = append(ps, Problem{f.ID, fmt.Sprintf("lists the operation %s twice", id)})
			case !ok:
				ps = append(ps, Problem{f.ID, fmt.Sprintf("the operation %s is not in the binding contract (%s)", id, known)})
			case isHealth(op):
				ps = append(ps, Problem{f.ID, fmt.Sprintf("the operation %s is the template's health route (GET %s), which the leaf already has: leave it out", id, HealthPath)})
			case builder[id] != "":
				ps = append(ps, Problem{f.ID, fmt.Sprintf("the operation %s is built by %s too: one task builds each operation", id, builder[id])})
			default:
				builder[id] = f.ID
			}
			listed[id] = true
		}
	}
	for _, o := range c.ops {
		if builder[o.ID] == "" && !isHealth(o) {
			ps = append(ps, Problem{"plan", fmt.Sprintf("no task builds the operation %s (%s %s) of the binding contract", o.ID, o.Method, o.Path)})
		}
	}
	return ps
}

// isHealth tells whether o is the API template's health route.
func isHealth(o APIOperation) bool { return o.Method == "GET" && o.Path == HealthPath }

// checkOpenAPI accepts one YAML document (JSON is YAML) that is a mapping with a string "openapi" and a mapping
// "paths".
func checkOpenAPI(contract string) error {
	dec := yaml.NewDecoder(strings.NewReader(contract))
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return fmt.Errorf("it does not parse as YAML: %w", err)
	}
	var more any
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return errors.New("it holds more than one YAML document")
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return errors.New("its root is not a mapping")
	}
	if v, ok := root["openapi"].(string); !ok || v == "" {
		return errors.New("it has no \"openapi\" version string")
	}
	if _, ok := root["paths"].(map[string]any); !ok {
		return errors.New("it has no \"paths\" mapping")
	}
	return nil
}

// ReadyOrder returns the tasks in the order they can be built: the plan's own order, with a task held
// back until everything it depends on is placed. It refuses a ring of dependencies.
func ReadyOrder(fs []Feature) ([]Feature, error) {
	done := map[string]bool{}
	var out []Feature
	left := slices.Clone(fs)
	for len(left) > 0 {
		next := slices.IndexFunc(left, func(f Feature) bool {
			return !slices.ContainsFunc(f.DependsOn, func(d string) bool { return !done[d] })
		})
		if next < 0 {
			var ring []string
			for _, f := range left {
				ring = append(ring, f.ID)
			}
			return nil, fmt.Errorf("these tasks depend on each other in a ring (or on a task that is not in the plan): %s", strings.Join(ring, ", "))
		}
		out = append(out, left[next])
		done[left[next].ID] = true
		left = slices.Delete(left, next, next+1)
	}
	return out, nil
}
