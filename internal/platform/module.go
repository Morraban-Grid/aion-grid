// Package platform is the public API of the platform module, which owns health, readiness,
// statistics, real-time events and rate limiting.
package platform

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/platform/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
)

const (
	checkTimeout = 3 * time.Second
	// limitTimeout is how long a request waits for the rate limiter before it is let through.
	limitTimeout = 200 * time.Millisecond
)

// Types of the module.
type (
	// RateLimiter keeps the token buckets of the clients.
	RateLimiter = ports.RateLimiter
	// Middleware runs before the generated server.
	Middleware = httpadapter.Middleware
)

// RateLimitSettings is the rate of each client and its burst.
type RateLimitSettings struct{ Rate, Burst int }

// RateLimitDependencies are what the limit needs from outside.
type RateLimitDependencies struct {
	Store    RateLimiter
	Logger   *slog.Logger
	ClientOf func(context.Context) (string, bool) // who made the request
}

// RateLimit limits the requests of each client (ADR-0097). A failure of the store lets them pass.
func RateLimit(settings RateLimitSettings, deps RateLimitDependencies) Middleware {
	limit := domain.Limit{Rate: settings.Rate, Burst: settings.Burst}
	limiter := app.NewLimiter(deps.Store, limit, limitTimeout, deps.Logger)
	return httpadapter.RateLimit(limiter, deps.ClientOf, deps.Logger)
}

// HealthChecker tells whether one dependency is reachable.
type HealthChecker = ports.HealthChecker

// Module is the wired platform module.
type Module struct {
	readiness *app.Readiness
	handler   http.Handler
}

// New wires the module with the dependencies to check.
func New(logger *slog.Logger, checkers ...HealthChecker) *Module {
	readiness := app.NewReadiness(logger, checkTimeout, checkers...)
	return &Module{readiness: readiness, handler: httpadapter.NewHandler(logger, readiness)}
}

// Handler serves /healthz and /readyz.
func (m *Module) Handler() http.Handler { return m.handler }

// Stopping marks the role as no longer ready.
func (m *Module) Stopping() { m.readiness.Stopping() }
