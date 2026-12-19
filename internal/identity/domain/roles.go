package domain

import "slices"

// The scopes that only read, which a viewer has (ADR-0138).
var readScopes = []string{ScopeTasksRead, ScopeDLQRead, ScopeSchedulesRead, ScopeQueuesRead, ScopeWorkersRead, ScopeEventsRead}

// The scopes that change things or show what only an admin sees. A new scope goes in one list.
var adminScopes = []string{ScopeTasksWrite, ScopeDLQWrite, ScopeSchedulesWrite, ScopeQueuesWrite, ScopeAuditRead}

// ScopesOf returns the rights that the token of a user with the role gets.
func ScopesOf(role Role) []string {
	switch role {
	case RoleAdmin:
		return slices.Concat(readScopes, adminScopes)
	case RoleViewer:
		return slices.Clone(readScopes)
	}
	return nil
}
