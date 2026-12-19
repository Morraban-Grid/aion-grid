package domain

import (
	"context"
	"slices"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// The scopes of machine clients (FR-036).
const (
	ScopeTasksRead  = "tasks:read"
	ScopeTasksWrite = "tasks:write"
	// ScopeDLQRead lists the dead letter queue and ScopeDLQWrite retries and discards its tasks (ADR-0109).
	ScopeDLQRead  = "dlq:read"
	ScopeDLQWrite = "dlq:write"
	// ScopeSchedulesRead reads the cron schedules and ScopeSchedulesWrite changes them (ADR-0115).
	ScopeSchedulesRead  = "schedules:read"
	ScopeSchedulesWrite = "schedules:write"
	// ScopeAuditRead reads the audit log (ADR-0117).
	ScopeAuditRead = "audit:read"
	// ScopeQueuesRead reads the queues, ScopeQueuesWrite pauses and resumes them, and ScopeWorkersRead reads the
	// workers (ADR-0122).
	ScopeQueuesRead  = "queues:read"
	ScopeQueuesWrite = "queues:write"
	ScopeWorkersRead = "workers:read"
	// ScopeEventsRead opens the stream of real-time events (ADR-0125).
	ScopeEventsRead = "events:read"
)

// Principal is who made a request: the client of a verified token and what it may do.
type Principal struct {
	ClientID string
	Scopes   []string
	// Subject and Role are those of a dashboard user; a machine client has no role (ADR-0137).
	Subject string
	Role    Role
}

// HasScope reports whether the principal was granted the scope.
func (p Principal) HasScope(scope string) bool { return slices.Contains(p.Scopes, scope) }

// Requirement is what an HTTP route needs: a scope of a machine client, or the role of a user.
// Path is the route pattern, as in `/tasks/:id`.
type Requirement struct {
	Method string
	Path   string
	Scope  string
	Role   Role // when set, the scope is not looked at
	// AnyUser asks for a user token of any role, and Public for no token at all.
	AnyUser bool
	Public  bool
}

// Reason tells why a token was refused. It is for logs and never reaches a client.
type Reason = kernel.Reason

// The reasons.
const (
	ReasonMissing     Reason = "missing"
	ReasonMalformed   Reason = "malformed"
	ReasonExpired     Reason = "expired"
	ReasonNotYetValid Reason = "not_yet_valid"
	ReasonSignature   Reason = "signature"
	ReasonIssuer      Reason = "issuer"
	ReasonAudience    Reason = "audience"
	ReasonClaims      Reason = "claims"
	ReasonKey         Reason = "key"
	ReasonKeys        Reason = "keys"
	ReasonScope       Reason = "scope"
	ReasonRole        Reason = "role"
)

type principalKey struct{}

// WithPrincipal returns a context that carries the principal of a request.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// PrincipalFrom returns the principal of a request, if it was authenticated.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}
