// Package identity is the public API of the identity module, which owns
// users, roles, OAuth2 clients, login and consent, and token verification.
package identity

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/http"
	jwtadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/jwt"
	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// The scopes of machine clients.
const (
	ScopeTasksRead  = domain.ScopeTasksRead
	ScopeTasksWrite = domain.ScopeTasksWrite
	ScopeDLQRead    = domain.ScopeDLQRead
	ScopeDLQWrite   = domain.ScopeDLQWrite

	ScopeSchedulesRead  = domain.ScopeSchedulesRead
	ScopeSchedulesWrite = domain.ScopeSchedulesWrite
	ScopeAuditRead      = domain.ScopeAuditRead
	ScopeQueuesRead     = domain.ScopeQueuesRead
	ScopeQueuesWrite    = domain.ScopeQueuesWrite
	ScopeWorkersRead    = domain.ScopeWorkersRead
	ScopeEventsRead     = domain.ScopeEventsRead
)

// Types of the module.
type (
	// Principal is who made a request.
	Principal = domain.Principal
	// Requirement is the scope that an HTTP route needs.
	Requirement = domain.Requirement
	// Middleware runs before the generated server.
	Middleware = httpadapter.Middleware
)

// WithPrincipal returns a context that carries the principal of a request.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return domain.WithPrincipal(ctx, principal)
}

// PrincipalFrom returns the principal of an authenticated request.
func PrincipalFrom(ctx context.Context) (Principal, bool) { return domain.PrincipalFrom(ctx) }

// AuthorizeUser checks that the principal is a user, of any role.
func AuthorizeUser(principal Principal) error { return app.AuthorizeUser(principal) }

// Settings tell which tokens are accepted.
type Settings struct {
	Issuer   string
	JWKSURL  string
	Audience string
}

// Dependencies are what the module needs from outside.
type Dependencies struct {
	Clock  kernel.Clock
	Logger *slog.Logger
	Client *http.Client // optional
}

// Module verifies access tokens.
type Module struct {
	auth   *app.Authenticator
	logger *slog.Logger
}

// New wires the module. Keys are read when the first token arrives, not here.
func New(settings Settings, deps Dependencies) (*Module, error) {
	if settings.Issuer == "" || settings.JWKSURL == "" || settings.Audience == "" {
		return nil, errors.New("identity: the issuer, the keys URL and the audience are needed")
	}
	verifier := jwtadapter.New(jwtadapter.Config{
		Issuer: settings.Issuer, Audience: settings.Audience, JWKSURL: settings.JWKSURL,
		Client: deps.Client, Clock: deps.Clock,
	})
	return &Module{auth: app.NewAuthenticator(verifier), logger: deps.Logger}, nil
}

// Middleware requires a valid token with the scope of each route of the table.
func (m *Module) Middleware(requirements ...[]Requirement) Middleware {
	var all []Requirement
	for _, list := range requirements {
		all = append(all, list...)
	}
	return httpadapter.Require(m.auth, all, m.logger)
}
