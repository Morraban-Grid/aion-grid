// Package scheduling is the public API of the scheduling module, which owns
// delayed tasks, cron schedules and leader election.
package scheduling

import (
	"log/slog"

	"github.com/Morraban-Grid/aion-grid/internal/identity"
	cronadapter "github.com/Morraban-Grid/aion-grid/internal/scheduling/adapters/cron"
	httpadapter "github.com/Morraban-Grid/aion-grid/internal/scheduling/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/app"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// The ports and data that the composition root and other modules see.
type (
	ScheduleRepository = ports.ScheduleRepository
	Transactor         = ports.Transactor
	LeaderLock         = ports.LeaderLock
	TaskSubmitter      = ports.TaskSubmitter
	TaskRequest        = ports.TaskRequest
	Auditor            = app.Auditor
	// Ticker fires the ticks of the cron schedules when its scheduler is the leader (spec 031).
	Ticker = app.Ticker
	// HTTPHandler serves the schedule operations of the REST API.
	HTTPHandler = httpadapter.Handler
)

// Settings are the configured values of the module.
type Settings struct {
	MaxPayload int64 // bytes
}

// Dependencies are what the API side of the module needs from outside.
type Dependencies struct {
	Repository ScheduleRepository
	Transactor Transactor
	Tasks      TaskSubmitter
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	Logger     *slog.Logger
}

// Module is the wired scheduling module.
type Module struct{ handler *HTTPHandler }

// New wires the schedule endpoints.
func New(settings Settings, deps Dependencies) *Module {
	schedules := app.NewSchedules(app.SchedulesConfig{
		Repository: deps.Repository, Transactor: deps.Transactor, Calendar: cronadapter.New(), Tasks: deps.Tasks,
		Audit: deps.Audit, Clock: deps.Clock, IDs: deps.IDs, MaxPayload: settings.MaxPayload, Logger: deps.Logger,
	})
	return &Module{handler: httpadapter.NewHandler(schedules, settings.MaxPayload)}
}

// HTTP returns the handler of the schedule endpoints.
func (m *Module) HTTP() *HTTPHandler { return m.handler }

// Middleware returns what has to run before the generated server.
func (m *Module) Middleware() httpadapter.Middleware { return m.handler.ReadBody }

// Scopes tells the scope that each route of the module needs.
func Scopes() []identity.Requirement { return httpadapter.Scopes() }

// TickerDependencies are what the leader loop needs from outside.
type TickerDependencies struct {
	Repository ScheduleRepository
	Transactor Transactor
	Tasks      TaskSubmitter
	Lock       LeaderLock
	Clock      kernel.Clock
	Logger     *slog.Logger
}

// NewTicker returns what fires the ticks that have come (FR-014, FR-015).
func NewTicker(deps TickerDependencies) *Ticker {
	return app.NewTicker(app.TickerConfig{
		Repository: deps.Repository, Transactor: deps.Transactor, Calendar: cronadapter.New(), Tasks: deps.Tasks,
		Lock: deps.Lock, Clock: deps.Clock, Logger: deps.Logger,
	})
}
