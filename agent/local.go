package agent

import (
	"fmt"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Local is where a local model runs and what it costs.
type Local struct {
	BaseURL string
	Context int
	Output  int
	Price   schema.Price
}

// ResolveLocal reads the role's local/<name> model from the model list: the server's address, the limits and the
// price. The role's own price wins over the list's.
func ResolveLocal(role schema.Role, list *schema.ModelList) (Local, error) {
	name, ok := schema.LocalModel(role.Model)
	if !ok {
		return Local{}, fmt.Errorf("model %s is not a local model", role.Model)
	}
	if list == nil {
		return Local{}, fmt.Errorf("model local/%s needs the model list, and factory.yaml names none (models: file:)", name)
	}
	m, ok := list.Models[name]
	if !ok {
		return Local{}, fmt.Errorf("model local/%s isn't in the model list", name)
	}
	l := Local{BaseURL: fmt.Sprintf("http://%s:%d/v1", list.Server.Name, list.Server.Port), Context: m.Context, Output: m.Output, Price: m.Price}
	if role.Price != nil {
		l.Price = *role.Price
	}
	return l, nil
}
