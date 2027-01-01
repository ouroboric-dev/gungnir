package schema

import "fmt"

// checkRoleEntries refuses an entry of roles that holds half of a choice, before the schema does, which would only name
// a missing property. An entry holds an agent and a model together, or neither and limits alone: a graph then chooses.
// The effort is chosen with the two, and options are those of the agent, so neither stands without them.
func checkRoleEntries(doc any) error {
	roles := child(doc, "roles")
	for _, name := range sortedKeys(roles) {
		role := child(roles, name)
		has := func(key string) bool { v, ok := role[key]; return ok && v != nil && v != "" }
		var fault string
		switch agent, model := has("agent"), has("model"); {
		case agent && model:
			continue
		case agent:
			fault = "agent without model"
		case model:
			fault = "model without agent"
		case has("reasoning"):
			fault = "reasoning without agent and model"
		case has("options"):
			fault = "options without agent and model"
		default:
			continue
		}
		return fmt.Errorf("roles.%s: %s; an entry names the agent and the model together, or holds only limits (inactivity) and leaves the choice to the graph", name, fault)
	}
	return nil
}
