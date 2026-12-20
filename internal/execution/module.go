// Package execution is the public API of the execution module, which owns
// the outbox relay, dispatch, handlers, retries, timeouts, the dead letter queue and workers.
package execution

import (
	"context"
	"log/slog"
	"time"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/execution/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Types and errors of the broker (ADR-0099).
type (
	// Broker holds the queues that workers take tasks from.
	Broker = ports.Broker
	// Job is what the broker needs to run a task.
	Job = domain.Job
	// Queue is one of the broker queues, such as go.default.
	Queue = domain.Queue
	// Weights tell how often each priority is taken.
	Weights = domain.Weights
	// Dispatcher publishes the tasks that wait in the outbox.
	Dispatcher = ports.Dispatcher
	// Relay publishes the outbox until it is stopped.
	Relay = app.Relay
	// RelaySettings are the times and sizes of the relay.
	RelaySettings = app.RelaySettings
)

// NewRelay returns the outbox relay.
func NewRelay(dispatcher Dispatcher, settings RelaySettings, logger *slog.Logger) *Relay {
	return app.NewRelay(dispatcher, settings, logger)
}

// Errors of the broker.
var (
	ErrAlreadyEnqueued = domain.ErrAlreadyEnqueued
	ErrActive          = domain.ErrActive
)

// NewQueue names the queue of a runtime (go or python) and a priority.
func NewQueue(runtime, priority string) (Queue, error) { return domain.NewQueue(runtime, priority) }

// Queues returns the four queues of a runtime with their weights.
func Queues(runtime string, weights Weights) (map[string]int, error) {
	return domain.Queues(runtime, weights)
}

// What a worker needs from the tasks and gives to handlers (spec 019).
type (
	Handler         = ports.Handler
	Handlers        = map[string]ports.Handler
	Attempts        = ports.Attempts
	ExecutionWriter = ports.ExecutionWriter
	Runner          = app.Runner
	Input           = domain.Input
	Result          = domain.Result
	BeginRequest    = domain.BeginRequest
	Start           = domain.Start
	Action          = domain.Action
	Ending          = domain.Ending
	Next            = domain.Next
)

// What to do with a job before running it, how an attempt ended and what follows.
const (
	ActionRun  = domain.ActionRun
	ActionDrop = domain.ActionDrop
	ActionWait = domain.ActionWait

	EndSucceeded   = domain.EndSucceeded
	EndFailed      = domain.EndFailed
	EndInterrupted = domain.EndInterrupted
	EndRejected    = domain.EndRejected
	EndTimedOut    = domain.EndTimedOut
	EndLost        = domain.EndLost

	NextDone  = domain.NextDone
	NextRetry = domain.NextRetry

	OutcomeSucceeded      = domain.OutcomeSucceeded
	OutcomeRetryableError = domain.OutcomeRetryableError
	OutcomePermanentError = domain.OutcomePermanentError
	OutcomeLost           = domain.OutcomeLost
	OutcomeTimeout        = domain.OutcomeTimeout
	OutcomeCancelled      = domain.OutcomeCancelled
	OutcomeRequeued       = domain.OutcomeRequeued
)

// NewRunner returns what runs the handlers of a worker.
func NewRunner(attempts Attempts, handlers Handlers, workerID kernel.ID, logger *slog.Logger) *Runner {
	return app.NewRunner(attempts, handlers, workerID, logger)
}

// The files of the tasks (spec 020).
type (
	ObjectStorage = ports.ObjectStorage
	File          = domain.File
	Object        = domain.Object
)

// Permanent marks an error of a handler that retrying cannot fix (ADR-0104).
func Permanent(err error) error { return domain.Permanent(err) }

// ChaosHandler returns the handler of chaos.run (spec 021).
func ChaosHandler() Handler { return app.Chaos{} }

// What email.send needs (spec 022).
type (
	Mailer  = ports.Mailer
	Message = domain.Message
)

// EmailHandler returns the handler of email.send.
func EmailHandler(mailer Mailer) Handler { return app.Email{Mailer: mailer} }

// What report.pdf needs (spec 023).
type (
	ReportRenderer = ports.ReportRenderer
	Report         = domain.Report
	Document       = domain.Document
)

// ReportHandler returns the handler of report.pdf.
func ReportHandler(renderer ReportRenderer, storage ObjectStorage) Handler {
	return app.ReportPDF{Renderer: renderer, Storage: storage}
}

// Execution is one attempt to run a task.
type Execution = domain.Execution

// Repository reads the executions.
type Repository = ports.Repository

// Module tells what happened to tasks.
type Module = app.History

// New wires the module.
func New(repository Repository) *Module { return app.NewHistory(repository) }

// The registry of the workers (spec 029).
type (
	Worker         = domain.Worker
	WorkerStatus   = domain.WorkerStatus
	LostWorker     = domain.LostWorker
	WorkerRegistry = ports.WorkerRegistry
	Presence       = app.Presence
	LostDetector   = app.LostDetector
)

// The states of a worker.
const (
	WorkerActive   = domain.WorkerActive
	WorkerDraining = domain.WorkerDraining
	WorkerLost     = domain.WorkerLost
	WorkerStopped  = domain.WorkerStopped
)

// PresenceConfig is what a worker needs to show that it is alive.
type PresenceConfig = app.PresenceConfig

// NewPresence returns what registers a worker and sends its heartbeats.
func NewPresence(config PresenceConfig) *Presence { return app.NewPresence(config) }

// DetectorConfig is what the lost-worker detector works with.
type DetectorConfig = app.DetectorConfig

// NewLostDetector returns what marks the workers that stopped sending heartbeats.
func NewLostDetector(config DetectorConfig) *LostDetector { return app.NewLostDetector(config) }

// LostBefore is the instant before which a heartbeat is too old.
func LostBefore(now time.Time, interval time.Duration, misses int) time.Time {
	return domain.LostBefore(now, interval, misses)
}

// RetentionStore is what the handler of system.retention deletes with (spec 032).
type RetentionStore = ports.Retention

// RetentionHandler returns the handler of system.retention. Days is AION_RETENTION_DAYS.
func RetentionHandler(store RetentionStore, days int, clock kernel.Clock, logger *slog.Logger) Handler {
	return app.Retention{Store: store, Days: days, Clock: clock, Logger: logger}
}

// The queues and the workers of the REST API (spec 033).
type (
	// QueueControl reads and pauses the queues of the broker.
	QueueControl = ports.QueueControl
	// WorkerLister reads the workers of the registry.
	WorkerLister = ports.WorkerLister
	// Auditor records the entries of the audit log.
	Auditor = app.Auditor
	// HTTPHandler serves the queue and worker endpoints.
	HTTPHandler = httpadapter.Handler
)

// QueueAPIConfig is what the endpoints of the queues and the workers need.
type QueueAPIConfig struct {
	Control QueueControl
	Workers WorkerLister
	Audit   Auditor
	Weights Weights
}

// NewHTTP returns the handler of the queue and worker endpoints.
func NewHTTP(config QueueAPIConfig) *HTTPHandler {
	return httpadapter.NewHandler(
		app.NewQueues(app.QueuesConfig{Control: config.Control, Audit: config.Audit, Weights: config.Weights}),
		app.NewWorkers(config.Workers))
}

// Scopes tells the scope that each route of the module needs.
func Scopes() []identity.Requirement { return httpadapter.Scopes() }

// QueueStats are the numbers of a queue, and QueueNotifier is told about the queues that changed.
type (
	QueueStats    = domain.QueueStats
	QueueNotifier = app.QueueNotifier
)

// NewQueueWatcher returns the loop body of the scheduler that tells which queues changed since its last round
// (ADR-0123). Run it with NewRelay, whose poll is AION_EVENTS_QUEUE_POLL.
func NewQueueWatcher(control QueueControl, weights Weights, notifier QueueNotifier) Dispatcher {
	queues := app.NewQueues(app.QueuesConfig{Control: control, Weights: weights})
	return app.NewQueueWatcher(queues, notifier)
}

// NewQueueList returns what reads the numbers of the eight queues.
func NewQueueList(control QueueControl, weights Weights) QueueList {
	return app.NewQueues(app.QueuesConfig{Control: control, Weights: weights})
}

// QueueList lists the queues with their numbers.
type QueueList interface {
	List(ctx context.Context) ([]domain.QueueStats, error)
}

// The gateway of the Python workers (spec 036).
type (
	// Gateway keeps the connected Python workers and gives them jobs.
	Gateway = app.Gateway
	// GatewayConfig is what the gateway needs.
	GatewayConfig = app.GatewayConfig
	// GatewayProcessor runs the jobs of the python queues on the connected workers.
	GatewayProcessor = app.GatewayProcessor
)

// NewGateway returns a gateway without workers.
func NewGateway(config GatewayConfig) *Gateway { return app.NewGateway(config) }

// NewGatewayProcessor returns the processor that the broker server of the gateway runs: its runner records
// the attempts and finds its handlers in the workers that are connected.
func NewGatewayProcessor(attempts Attempts, gateway *Gateway, runnerID kernel.ID, logger *slog.Logger) *GatewayProcessor {
	return app.NewGatewayProcessor(gateway, app.NewRunnerWithHandlers(attempts, gateway.Handlers(), runnerID, logger))
}
