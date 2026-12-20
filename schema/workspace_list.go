package schema

// WorkspaceList is the workspaces of the run dashboard (ygg.workspace-list/v1): each with the runs that are live now
// and the runs it holds. A builder gives an empty list, never nil: a nil slice is written as null, which the schema refuses.
type WorkspaceList struct {
	Workspaces []WorkspaceListEntry `json:"workspaces"`
}

// WorkspaceListEntry is one workspace. Name is a valid workspace name, or "unassigned" for the runs of no workspace.
type WorkspaceListEntry struct {
	Name    string `json:"name"`
	Running int    `json:"running"`
	Total   int    `json:"total"`
}
