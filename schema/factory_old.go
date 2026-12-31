package schema

import (
	"errors"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The keys of factory.yaml that endpoints took the place of. A role's model also held its place, as in
// openrouter/z-ai/glm-5.
var (
	oldBlocks   = []string{"credentials", "models"}
	oldRoleKeys = []string{"images", "price"}
)

// ParseFactoryOfOldRun parses the factory.yaml of a run for a command that only reads or cleans it. It takes a config
// from before endpoints too, and drops what is gone from it: nothing starts from such a config, so no command of
// credentials comes out of it. A tracker's token and what stands under endpoints are read as ParseFactory reads them.
func ParseFactoryOfOldRun(file string, data []byte, ad Adapters) (*Factory, error) {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return nil, err
	}
	if root, ok := doc.(map[string]any); ok {
		for _, key := range oldBlocks {
			delete(root, key)
		}
		roles := child(root, "roles")
		for name := range roles {
			for _, key := range oldRoleKeys {
				delete(child(roles, name), key)
			}
		}
	}
	// data still holds the old keys. The schema refused every other unknown key.
	return parseFactory(file, doc, data, ad, unmarshalWithoutOld)
}

// unmarshalWithoutOld is yaml.Unmarshal into a Factory that then loses what is gone from the format.
func unmarshalWithoutOld(data []byte, v any) error {
	err := yaml.Unmarshal(data, v)
	f := v.(*Factory)
	f.Credentials, f.Models = nil, nil
	for name, r := range f.Roles {
		r.Price, r.Images = nil, false
		f.Roles[name] = r
	}
	return err
}

// newModelLines is an entry of a model at its endpoint. In these lines, <…> is the operator's to fill in.
const newModelLines = `endpoints:
  <endpoint>:
    models:
      <model>: {as: <name>, context: <tokens>, output: <tokens>, images: true, price: {input: <dollars>, output: <dollars>}}`

// checkOldForms refuses a config from before endpoints, and shows the lines that take the place of each old key. It
// repeats no value of the config, since a credential's command stands there.
func checkOldForms(doc any) error {
	root, _ := doc.(map[string]any)
	var found []string
	if old, ok := root["credentials"]; ok {
		names, _ := old.(map[string]any)
		lines := "endpoints:"
		for _, name := range []string{EndpointClaude, EndpointOpenRouter} {
			if _, ok := names[name]; ok || len(names) == 0 {
				lines += "\n  " + name + ":\n    credential: {command: [<program>, <argument>]}"
			}
		}
		found = append(found, "credentials: gone, since a credential stands at its endpoint, with the same command. In its place:\n"+lines)
	}
	if _, ok := root["models"]; ok {
		found = append(found, `models: gone, since a server of your own is an endpoint, with the models that it serves. In its place:
endpoints:
  home:
    url: http://127.0.0.1:<port>/v1
    paid: false
    models:
      <model>: {context: <tokens>, output: <tokens>}`)
	}
	var facts, places []string
	roles := child(doc, "roles")
	for _, name := range sortedKeys(roles) {
		role := child(roles, name)
		for _, key := range oldRoleKeys {
			if _, ok := role[key]; ok {
				facts = append(facts, "roles."+name+"."+key)
			}
		}
		if model, _ := role["model"].(string); strings.Contains(model, "/") {
			places = append(places, "roles."+name+".model")
		}
	}
	if len(facts) > 0 {
		found = append(found, strings.Join(facts, ", ")+": gone, since pictures and the price are facts of the model at its endpoint. In its place, with what holds there:\n"+newModelLines)
	}
	if len(places) > 0 {
		found = append(found, strings.Join(places, ", ")+": a model's name holds no place and no /; its endpoint has its own name for it. In its place:\n"+
			"roles:\n  <role>: {agent: <agent>, model: <model>}\n"+newModelLines)
	}
	if len(found) == 0 {
		return nil
	}
	return errors.New(strings.Join(found, "\n"))
}
