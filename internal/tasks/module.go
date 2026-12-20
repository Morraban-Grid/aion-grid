// Package tasks is the public API of the tasks module, which owns
// the task aggregate, state machine, registry, submission, queries, cancellation and idempotency.
package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	httpadapter "github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/adapters/jsonschema"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/app"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/ports"
)

// The data and ports that the composition root and other modules see.
type (
	Snapshot         = domain.Snapshot
	OutboxEvent      = domain.OutboxEvent
	KeyRecord        = ports.KeyRecord
	ExistingKey      = ports.ExistingKey
	TaskRepository   = ports.TaskRepository
	OutboxWriter     = ports.OutboxWriter
	Transactor       = ports.Transactor
	Auditor          = app.Auditor
	Summary          = domain.Summary
	TaskFilter       = ports.TaskFilter
	TaskReader       = ports.TaskReader
	ExecutionLister  = app.ExecutionLister
	OutboxReader     = ports.OutboxReader
	ClaimedEvent     = ports.ClaimedEvent
	Dispatcher       = app.Dispatcher
	DLQRepository    = ports.DLQRepository
	CancelRepository = ports.CancelRepository

	ScheduleReader    = ports.ScheduleReader
	AttemptRepository = ports.AttemptRepository
	Attempts          = app.Attempts
	Metrics           = ports.Metrics
)

// Settings are the configured values of the module.
type Settings struct {
	DefaultTimeout    time.Duration
	DefaultMaxRetries int
	MaxPayload        int64 // bytes
	IdempotencyTTL    time.Duration
}

// Dependencies are what the module needs from outside.
type Dependencies struct {
	Metrics    Metrics // optional
	Tasks      TaskRepository
	Reader     TaskReader
	DLQ        DLQRepository
	Canceller  CancelRepository
	Executions ExecutionLister
	Outbox     OutboxWriter
	Transactor Transactor
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	Logger     *slog.Logger
}

// HTTPHandler serves the task operations of the REST API.
type HTTPHandler = httpadapter.Handler

// Module is the wired tasks module.
type Module struct{ handler *HTTPHandler }

// New builds the task type registry and the use cases. The error names the environment variable
// that is not allowed.
func New(settings Settings, dependencies Dependencies) (*Module, error) {
	registry, err := newRegistry(settings)
	if err != nil {
		return nil, err
	}
	submitter := app.NewSubmitter(app.SubmitterConfig{
		Metrics:    dependencies.Metrics,
		Registry:   registry,
		Tasks:      dependencies.Tasks,
		Outbox:     dependencies.Outbox,
		Transactor: dependencies.Transactor,
		Audit:      dependencies.Audit,
		Clock:      dependencies.Clock,
		IDs:        dependencies.IDs,
		KeyTTL:     settings.IdempotencyTTL,
		Logger:     dependencies.Logger,
	})
	queries := app.NewQueries(dependencies.Reader, dependencies.Executions)
	dlq := app.NewDLQ(app.DLQConfig{
		Repository: dependencies.DLQ, Outbox: dependencies.Outbox, Transactor: dependencies.Transactor,
		Audit: dependencies.Audit, Clock: dependencies.Clock, IDs: dependencies.IDs, Logger: dependencies.Logger,
	})
	canceller := app.NewCanceller(app.CancellerConfig{
		Repository: dependencies.Canceller, Outbox: dependencies.Outbox, Transactor: dependencies.Transactor,
		Audit: dependencies.Audit, Clock: dependencies.Clock, IDs: dependencies.IDs, Logger: dependencies.Logger,
	})
	return &Module{handler: httpadapter.NewHandler(registry, submitter, queries, dlq, canceller, settings.MaxPayload)}, nil
}

// newRegistry checks the settings and builds the task type registry, which is the same for every
// role: the runtime of a type has to be the same everywhere.
func newRegistry(settings Settings) (*app.Registry, error) {
	chaos := domain.ChaosRun(settings.DefaultTimeout, settings.DefaultMaxRetries)
	var errs []error
	if d := settings.DefaultTimeout; d <= 0 || d%time.Second != 0 || d > chaos.MaxTimeout {
		errs = append(errs, fmt.Errorf("AION_DEFAULT_TIMEOUT: expected whole seconds up to %s", chaos.MaxTimeout))
	}
	if n := settings.DefaultMaxRetries; n < 0 || n > domain.MaxClientRetries {
		errs = append(errs, fmt.Errorf("AION_DEFAULT_MAX_RETRIES: expected at most %d", domain.MaxClientRetries))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return app.NewRegistry([]domain.TaskType{chaos, domain.CSVProcess(settings.DefaultMaxRetries), domain.EmailSend(settings.DefaultMaxRetries), domain.ImageResize(settings.DefaultMaxRetries), domain.ReportPDF(settings.DefaultMaxRetries), domain.Retention(settings.DefaultMaxRetries)}, jsonschema.NewCompiler())
}

// DispatcherDependencies are what the dispatcher of the outbox needs from outside.
type DispatcherDependencies struct {
	Claims     OutboxReader
	Tasks      TaskRepository
	Broker     execution.Broker
	Transactor Transactor
	Audit      Auditor
	Clock      kernel.Clock
	Logger     *slog.Logger
}

// NewDispatcher returns what publishes the tasks of the outbox to the broker (spec 018).
func NewDispatcher(settings Settings, deps DispatcherDependencies) (*Dispatcher, error) {
	registry, err := newRegistry(settings)
	if err != nil {
		return nil, err
	}
	return app.NewDispatcher(app.DispatcherConfig{
		Claims: deps.Claims, Tasks: deps.Tasks, Broker: deps.Broker, Transactor: deps.Transactor,
		Audit: deps.Audit, Registry: registry, Clock: deps.Clock, Logger: deps.Logger,
	}), nil
}

// ReleaserDependencies are what the release of the delayed tasks needs from outside.
type ReleaserDependencies struct {
	Due        ScheduleReader
	Tasks      TaskRepository
	Transactor Transactor
	Audit      Auditor
	Clock      kernel.Clock
	Logger     *slog.Logger
}

// releaseRound lets the relay loop run the releaser.
type releaseRound struct{ releaser *app.Releaser }

func (r releaseRound) DispatchBatch(ctx context.Context, limit int) (int, error) {
	return r.releaser.ReleaseBatch(ctx, limit)
}

// NewReleaser returns what moves the delayed tasks whose time has come to queued (spec 024).
func NewReleaser(deps ReleaserDependencies) execution.Dispatcher {
	return releaseRound{releaser: app.NewReleaser(app.ReleaserConfig{
		Due: deps.Due, Tasks: deps.Tasks, Transactor: deps.Transactor, Audit: deps.Audit,
		Clock: deps.Clock, Logger: deps.Logger,
	})}
}

// AttemptsDependencies are what the changes of a worker need from outside.
type AttemptsDependencies struct {
	Metrics    Metrics // optional
	Tasks      AttemptRepository
	Executions execution.ExecutionWriter
	Transactor Transactor
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	Logger     *slog.Logger
}

// NewAttempts returns what changes a task as its attempts start and end (spec 019).
func NewAttempts(deps AttemptsDependencies) *Attempts {
	return app.NewAttempts(app.AttemptsConfig{
		Metrics: deps.Metrics,
		Tasks:   deps.Tasks, Executions: deps.Executions, Transactor: deps.Transactor, Audit: deps.Audit,
		Clock: deps.Clock, IDs: deps.IDs, Logger: deps.Logger,
	})
}

// Scopes tells the scope that each route of the module needs.
func Scopes() []identity.Requirement { return httpadapter.Scopes() }

// HTTP returns the handler of the task endpoints.
func (m *Module) HTTP() *HTTPHandler { return m.handler }

// Middleware returns what has to run before the generated server.
func (m *Module) Middleware() httpadapter.Middleware { return m.handler.ReadSubmission }

// Submitter creates tasks for the modules that do it by themselves, such as the cron schedules.
type Submitter = app.Submitter

// SubmitCommand is one submission.
type SubmitCommand = app.SubmitCommand

// SubmitterDependencies are what a submission needs from outside.
type SubmitterDependencies struct {
	Metrics    Metrics // optional
	Tasks      TaskRepository
	Outbox     OutboxWriter
	Transactor Transactor
	Audit      Auditor
	Clock      kernel.Clock
	IDs        kernel.IDGenerator
	Logger     *slog.Logger
}

// NewSubmitter returns what creates tasks with the same checks, outbox and audit as the API (FR-014).
func NewSubmitter(settings Settings, deps SubmitterDependencies) (*Submitter, error) {
	registry, err := newRegistry(settings)
	if err != nil {
		return nil, err
	}
	return app.NewSubmitter(app.SubmitterConfig{
		Metrics:  deps.Metrics,
		Registry: registry, Tasks: deps.Tasks, Outbox: deps.Outbox, Transactor: deps.Transactor, Audit: deps.Audit,
		Clock: deps.Clock, IDs: deps.IDs, KeyTTL: settings.IdempotencyTTL, Logger: deps.Logger,
	}), nil
}

// Request and Options are what a client asks for a task, as the API reads them.
type (
	Request  = app.Request
	Options  = domain.Options
	Priority = domain.Priority
)
