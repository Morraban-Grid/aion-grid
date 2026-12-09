// Package execution is the public API of the execution module, which owns
// the outbox relay, dispatch, handlers, retries, timeouts, the dead letter queue and workers.
package execution

import (
	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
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
)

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

// Execution is one attempt to run a task.
type Execution = domain.Execution

// Repository reads the executions.
type Repository = ports.Repository

// Module tells what happened to tasks.
type Module = app.History

// New wires the module.
func New(repository Repository) *Module { return app.NewHistory(repository) }
