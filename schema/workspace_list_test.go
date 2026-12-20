package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

const goodWorkspaceList = `{"workspaces": [{"name": "example-studio", "running": 1, "total": 4}, {"name": "unassigned", "running": 0, "total": 0}]}`

func TestWorkspaceListSchema(t *testing.T) {
	if err := Validate(ContractWorkspaceList, []byte(goodWorkspaceList)); err != nil {
		t.Fatalf("Validate(good list) = %v; want nil", err)
	}
	got, err := Decode[WorkspaceList](ContractWorkspaceList, []byte(goodWorkspaceList))
	if err != nil || len(got.Workspaces) != 2 || got.Workspaces[0].Total != 4 {
		t.Fatalf("Decode = %+v, %v", got, err)
	}
	bad := map[string]string{
		"a capital name":     strings.Replace(goodWorkspaceList, "example-studio", "Bad", 1),
		"a slash":            strings.Replace(goodWorkspaceList, "example-studio", "a/b", 1),
		"the name api":       strings.Replace(goodWorkspaceList, "example-studio", "api", 1),
		"a negative running": strings.Replace(goodWorkspaceList, `"running": 1`, `"running": -1`, 1),
		"a negative total":   strings.Replace(goodWorkspaceList, `"total": 4`, `"total": -4`, 1),
		"an extra property":  strings.Replace(goodWorkspaceList, `"total": 4`, `"total": 4, "x": 1`, 1),
		"an extra list key":  strings.Replace(goodWorkspaceList, `{"workspaces"`, `{"x": 1, "workspaces"`, 1),
		"a missing total":    strings.Replace(goodWorkspaceList, `, "total": 4`, ``, 1),
		"a null workspaces":  `{"workspaces": null}`,
	}
	for name, doc := range bad {
		if err := Validate(ContractWorkspaceList, []byte(doc)); err == nil {
			t.Errorf("%s: Validate = nil; want an error", name)
		}
	}
}

func TestWorkspaceListEmpty(t *testing.T) {
	raw, _ := json.Marshal(WorkspaceList{Workspaces: []WorkspaceListEntry{}})
	if err := Validate(ContractWorkspaceList, raw); err != nil {
		t.Errorf("an empty list: Validate = %v; want nil", err)
	}
}

func TestContractsListWorkspaceList(t *testing.T) {
	for _, c := range Contracts() {
		if c == ContractWorkspaceList {
			if _, ok := c.SchemaFile(); !ok {
				t.Error("the workspace list has no schema file")
			}
			return
		}
	}
	t.Error("Contracts() does not list ygg.workspace-list/v1")
}
