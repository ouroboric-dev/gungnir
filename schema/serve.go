package schema

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Serve says which endpoints serve the steps of a run. A run file holds all of it. serve in factory.yaml, the
// operator's standing choice, holds Default alone, since the steps differ from graph to graph.
type Serve struct {
	Default []string          `yaml:"default"` // endpoints: a step goes to the first that serves its model in its agent's protocol
	Steps   map[string]string `yaml:"steps"`   // a step's name: its endpoint, before Default. Whether the graph has the step is Odin's to check
}

// Choice is the agent and the model of a role, and the effort. They are chosen together: where an effort is left out,
// the one of another choice does not take its place.
type Choice struct {
	Agent     string `yaml:"agent"`
	Model     string `yaml:"model"`               // its common name, which says nothing of who serves it
	Reasoning string `yaml:"reasoning,omitempty"` // as Role.Reasoning
}

// ParseRunFile parses a run file, which ygg run --serve takes. endpoints are those of the run's config.
func ParseRunFile(file string, data []byte, endpoints map[string]Endpoint) (*Serve, error) {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return nil, err
	}
	if err := checkStepNames(doc); err != nil {
		return nil, hidePasswords(fmt.Errorf("%s: %w", file, err))
	}
	var s Serve
	if err := parseYAML(file, "run-file.schema.json", data, &s); err != nil {
		return nil, err
	}
	if err := s.Check(endpoints); err != nil {
		return nil, hidePasswords(fmt.Errorf("%s: %w", file, err))
	}
	return &s, nil
}

// stepName is the form of the name that a step has in the graph as it is run: an id, or the ids of a loop and its reviewer.
var stepName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// checkStepNames refuses a name under steps that no graph can have, before the schema does. It quotes the name, which
// may hold a line break.
func checkStepNames(doc any) error {
	for _, step := range sortedKeys(child(doc, "steps")) {
		if !stepName.MatchString(step) {
			return fmt.Errorf("steps: %q is not a step's name (a-z, 0-9 and '-', starting with a letter)", step)
		}
	}
	return nil
}

// Check refuses an endpoint that is not one of endpoints. ParseFactory and ParseRunFile have asked it.
func (s Serve) Check(endpoints map[string]Endpoint) error {
	known := func(at, entry, name string) error {
		if _, ok := endpoints[name]; ok {
			return nil
		}
		has := strings.Join(sortedKeys(endpoints), ", ")
		if has == "" {
			has = "none"
		}
		if len(name) >= longName {
			return fmt.Errorf("%s: %s is not an endpoint of factory.yaml (it has: %s); it is not shown, since a text that long may be a credential", at, entry, has)
		}
		return fmt.Errorf("%s: %q is not an endpoint of factory.yaml (it has: %s)", at, name, has)
	}
	for i, name := range s.Default {
		if err := known("default", fmt.Sprintf("entry %d", i+1), name); err != nil {
			return err
		}
	}
	for _, step := range sortedKeys(s.Steps) {
		if err := known("steps."+step, "its value", s.Steps[step]); err != nil {
			return err
		}
	}
	return nil
}

// check refuses a model's name that is no common name.
func (c Choice) check() error {
	switch {
	case strings.Contains(c.Model, "/"):
		return fmt.Errorf("model: %q: a model's name holds no place and no /; the operator says who serves it", c.Model)
	case !localName.MatchString(c.Model):
		return fmt.Errorf("model: %q is not a model's common name (1 to 64 characters from a-z, 0-9, '.', '_' and '-', starting with a letter or digit)", c.Model)
	}
	return nil
}

// checkReplaceKeys refuses a bad name of a graph or a role under replace before the schema does, which would report it
// at another place.
func checkReplaceKeys(doc any) error {
	replace := child(doc, "replace")
	for _, graph := range sortedKeys(replace) {
		if _, err := ParseRef(graph); err != nil && !partName.MatchString(graph) {
			return fmt.Errorf("replace: %q is not a graph's name (<library>/<graph>, or the name of a graph pack)", graph)
		}
		for _, role := range sortedKeys(child(replace, graph)) {
			if !roleName.MatchString(role) {
				return fmt.Errorf("replace.%s: %q is not a role name", graph, role)
			}
		}
	}
	return nil
}

// checkPlaces holds serve and replace to what the schema cannot say. Whether a graph has the role that an entry of
// replace names is Odin's to check.
func (f *Factory) checkPlaces(ad Adapters) error {
	if f.Serve != nil {
		if err := f.Serve.Check(f.Endpoints); err != nil {
			return fmt.Errorf("serve.%w", err)
		}
	}
	for _, graph := range sortedKeys(f.Replace) {
		for _, role := range sortedKeys(f.Replace[graph]) {
			c := f.Replace[graph][role]
			err := c.check()
			switch {
			case err != nil:
			case !ad.Known(c.Agent):
				err = fmt.Errorf("agent: %q is not one of %s", c.Agent, strings.Join(ad.Names(), ", "))
			case f.Sandbox == nil && ad.SandboxOnly(c.Agent):
				err = errors.New("agent: " + c.Agent + " runs only in a sandbox; add a sandbox section (spec §6)")
			}
			if err != nil {
				return fmt.Errorf("replace.%s.%s.%w", graph, role, err)
			}
		}
	}
	return nil
}
