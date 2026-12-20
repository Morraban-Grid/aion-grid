// Package platform is the public API of the platform module, which owns health, readiness,
// statistics, real-time events and rate limiting.
package platform

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/identity"
	httpadapter "github.com/Morraban-Grid/aion-grid/internal/platform/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/platform/adapters/metrics"
	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	checkTimeout = 3 * time.Second
	// limitTimeout is how long a request waits for the rate limiter before it is let through.
	limitTimeout = 200 * time.Millisecond
	// publishTimeout is how long an event waits for Redis (ADR-0123).
	publishTimeout = time.Second
	// hubBuffer is how many events wait for one client of the stream, and the backoff of the subscription
	// is the one of ADR-0124.
	hubBuffer  = 64
	backoffMin = 100 * time.Millisecond
	backoffMax = 5 * time.Second
)

// Types of the module.
type (
	// RateLimiter keeps the token buckets of the clients.
	RateLimiter = ports.RateLimiter
	// Middleware runs before the generated server.
	Middleware = httpadapter.Middleware
)

// RateLimitSettings is the rate of each client and its burst.
type RateLimitSettings struct {
	Rate, Burst int
	// UserRate and UserBurst are those of a person, when UserOf tells that one made the request.
	UserRate, UserBurst int
}

// RateLimitDependencies are what the limit needs from outside.
type RateLimitDependencies struct {
	Store    RateLimiter
	Logger   *slog.Logger
	ClientOf func(context.Context) (string, bool) // who made the request
	UserOf   func(context.Context) (string, bool) // the person who made it, if one did; optional
}

// RateLimit limits the requests of each client (ADR-0097) and, with their own rate, of each user
// (ADR-0138). A failure of the store lets them pass.
func RateLimit(settings RateLimitSettings, deps RateLimitDependencies) Middleware {
	of := func(rate, burst int, who func(context.Context) (string, bool)) Middleware {
		limiter := app.NewLimiter(deps.Store, domain.Limit{Rate: rate, Burst: burst}, limitTimeout, deps.Logger)
		return httpadapter.RateLimit(limiter, who, deps.Logger)
	}
	clients := of(settings.Rate, settings.Burst, deps.ClientOf)
	if deps.UserOf == nil {
		return clients
	}
	users := of(settings.UserRate, settings.UserBurst, deps.UserOf)
	return httpadapter.Either(deps.UserOf, users, clients)
}

// Measures of a role (spec 051).
type (
	// Metrics counts and serves the measures.
	Metrics = metrics.Metrics
	// Reading is one value of a gauge.
	Reading = metrics.Reading
	// MetricSources read what the whole system has now.
	MetricSources = metrics.Sources
)

// NewMetrics returns the measures of a role, with those of the Go process.
func NewMetrics() *Metrics { return metrics.New() }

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

// Types of the real-time events.
type (
	// Events publishes the events.
	Events = app.Events
	// EventPublisher sends an encoded event to every API instance.
	EventPublisher = ports.EventPublisher
	// EventSubscriber subscribes to the events.
	EventSubscriber = ports.EventSubscriber
	// Hub gives the events to the open streams of an API instance.
	Hub = app.Hub
	// Streamer serves GET /events.
	Streamer = httpadapter.Streamer
)

// NewEvents returns the publisher of events; a failure to publish is logged and never returned (ADR-0123).
func NewEvents(publisher EventPublisher, clock kernel.Clock, logger *slog.Logger) *Events {
	return app.NewEvents(publisher, clock, publishTimeout, logger)
}

// NewHub returns the hub of an API instance, which serves at most maxClients streams (ADR-0124).
func NewHub(subscriber EventSubscriber, clock kernel.Clock, maxClients int, logger *slog.Logger) *Hub {
	return app.NewHub(subscriber, clock, app.HubSettings{
		MaxClients: maxClients, Buffer: hubBuffer, BackoffMin: backoffMin, BackoffMax: backoffMax,
	}, logger)
}

// NewStreamer returns the handler of GET /events.
func NewStreamer(hub *Hub, heartbeat time.Duration) *Streamer {
	return httpadapter.NewStreamer(hub, heartbeat)
}

// Scopes tells the scope that each route of the module needs.
func Scopes() []identity.Requirement { return httpadapter.Scopes() }
