package ports

import (
	"context"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Handler does the work of one task type. It may be called more than once for a task, so it has to
// be safe to repeat, and it should stop when the context ends.
type Handler interface {
	Handle(ctx context.Context, input domain.Input) (domain.Result, error)
}

// HandlerSet finds the handler of a task type. A set may change while the runner works, as the
// task types that the connected Python workers declare.
type HandlerSet interface {
	// Handler returns the handler of the type, if there is one now.
	Handler(taskType string) (Handler, bool)
}

// Attempts changes the task as its attempts start and end. The tasks module provides it.
type Attempts interface {
	// Begin starts an attempt, or says why the job is not run.
	Begin(ctx context.Context, request domain.BeginRequest) (domain.Start, error)
	// Finish saves how a started attempt ended.
	Finish(ctx context.Context, start domain.Start, ending domain.Ending) (domain.Next, error)
}

// ExecutionWriter stores the attempts. It joins the transaction of the context.
type ExecutionWriter interface {
	// Open stores an attempt that is running.
	Open(ctx context.Context, execution domain.Execution) error
	// Close records how an attempt ended.
	Close(ctx context.Context, id kernel.ID, outcome, message string, at time.Time) error
	// FindOpen returns the attempt of a task that has not ended, if there is one.
	FindOpen(ctx context.Context, taskID kernel.ID) (domain.Execution, bool, error)
	// Count returns how many attempts a task has had.
	Count(ctx context.Context, taskID kernel.ID) (int, error)
}

// Processor runs delivered jobs.
type Processor interface {
	Run(ctx context.Context, delivery domain.Delivery) domain.Verdict
	// Drain waits for the running jobs. When the context ends it interrupts them.
	Drain(ctx context.Context)
}
