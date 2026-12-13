package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// Broker holds the queues that workers take tasks from (ADR-0099).
type Broker interface {
	// Enqueue publishes a job. It returns domain.ErrAlreadyEnqueued when the task is already in
	// the broker, and an error of the kind unavailable when the broker cannot be reached.
	Enqueue(ctx context.Context, job domain.Job) error
	// Remove takes a task out of the broker before it runs. A task that is not there, or that is
	// dead, is not an error; one that is running is left alone and domain.ErrActive is returned.
	Remove(ctx context.Context, queue domain.Queue, taskID string) error
	// Cancel tells the worker that runs a task to cancel its handler (ADR-0112). A task that nobody
	// runs is not an error, and an error of the kind unavailable says the broker cannot be reached.
	Cancel(ctx context.Context, taskID string) error
}
