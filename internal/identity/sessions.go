package identity

import (
	"context"
	"log/slog"
	"strings"
	"time"

	argon2adapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/argon2"
	httpadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/http"
	hydraadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/hydra"
	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
)

// accessTokenLifespan is short, so that a deactivation reaches the tokens soon (ADR-0138).
const accessTokenLifespan = 15 * time.Minute

// Types of the sessions of the dashboard.
type (
	// SessionsHandler serves /auth.
	SessionsHandler = httpadapter.Sessions
	// LoginLimiter counts the login attempts.
	LoginLimiter = ports.LoginLimiter
)

// SessionsDependencies are what login, consent and logout need.
type SessionsDependencies struct {
	Repository UserRepository
	Limiter    LoginLimiter
	AdminURL   string // of Hydra
	Audience   string
	Logger     *slog.Logger
}

// Sessions answers the challenges of Hydra.
type Sessions struct{ handler *httpadapter.Sessions }

// NewSessions wires login, consent and logout.
func NewSessions(deps SessionsDependencies) *Sessions {
	service := app.NewSessions(app.SessionsDependencies{
		Repository: deps.Repository, Hasher: argon2adapter.New(), Provider: hydraadapter.New(deps.AdminURL),
		Limiter: deps.Limiter, Audience: deps.Audience, Logger: deps.Logger,
	})
	return &Sessions{handler: httpadapter.NewSessions(service)}
}

// HTTP returns the handler of the routes and Middleware the one that reads their bodies.
func (s *Sessions) HTTP() *SessionsHandler { return s.handler }

// Middleware reads the bodies of the /auth routes.
func (s *Sessions) Middleware() Middleware { return s.handler.ReadBody }

// SessionScopes tells what each /auth route needs.
func SessionScopes() []Requirement { return httpadapter.SessionScopes() }

// RegisterDashboard creates or updates the OAuth2 client of the dashboard in Hydra.
func RegisterDashboard(ctx context.Context, adminURL, dashboardURL, audience string) error {
	base := strings.TrimRight(dashboardURL, "/")
	var provider ports.OAuthProvider = hydraadapter.New(adminURL)
	return provider.SaveClient(ctx, ports.DashboardClient{
		ID: app.DashboardClientID, Name: "Aion dashboard",
		RedirectURI: base + "/auth/callback", PostLogoutURI: base + "/",
		Scopes: append([]string{"openid"}, domain.ScopesOf(domain.RoleAdmin)...), Audience: audience,
		AccessTokenLifespan: accessTokenLifespan,
	})
}
