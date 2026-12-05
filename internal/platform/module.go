// Package platform is the public API of the platform module, which owns health, readiness,
// statistics, real-time events and rate limiting.
package platform

import (
	"log/slog"
	"net/http"
	"time"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/platform/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
)

const checkTimeout = 3 * time.Second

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
