// Package execution is the public API of the execution module, which owns
// the outbox relay, dispatch, handlers, retries, timeouts, the dead letter queue and workers.
package execution

import (
	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
)

// Execution is one attempt to run a task.
type Execution = domain.Execution

// Repository reads the executions.
type Repository = ports.Repository

// Module tells what happened to tasks.
type Module = app.History

// New wires the module.
func New(repository Repository) *Module { return app.NewHistory(repository) }
