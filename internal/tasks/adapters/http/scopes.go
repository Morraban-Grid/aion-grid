package httpadapter

import "github.com/Morraban-Grid/aion-grid/internal/identity"

// Scopes tells the scope that each route of the module needs. The authentication refuses a route
// that is not in this table, and a test compares the table with api/openapi.yaml.
func Scopes() []identity.Requirement {
	return []identity.Requirement{
		{Method: "POST", Path: "/api/v1/tasks", Scope: identity.ScopeTasksWrite},
		{Method: "GET", Path: "/api/v1/tasks", Scope: identity.ScopeTasksRead},
		{Method: "GET", Path: "/api/v1/tasks/:id", Scope: identity.ScopeTasksRead},
		{Method: "GET", Path: "/api/v1/tasks/:id/executions", Scope: identity.ScopeTasksRead},
		{Method: "POST", Path: "/api/v1/tasks/:id/cancel", Scope: identity.ScopeTasksWrite},
		{Method: "GET", Path: "/api/v1/task-types", Scope: identity.ScopeTasksRead},
		{Method: "GET", Path: "/api/v1/dlq", Scope: identity.ScopeDLQRead},
		{Method: "POST", Path: "/api/v1/dlq/retry", Scope: identity.ScopeDLQWrite},
		{Method: "POST", Path: "/api/v1/dlq/discard", Scope: identity.ScopeDLQWrite},
	}
}
