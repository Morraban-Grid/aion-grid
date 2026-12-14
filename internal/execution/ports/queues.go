package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// QueueControl reads and pauses the broker queues (ADR-0120, ADR-0121).
type QueueControl interface {
	// State returns the state of a queue; a queue that the broker does not know has the zero state.
	State(ctx context.Context, queue domain.Queue) (domain.QueueState, error)
	// Pause stops the workers from taking tasks of the queue, and tells whether it was paused before.
	Pause(ctx context.Context, queue domain.Queue) (wasPaused bool, err error)
	// Resume undoes Pause, and tells whether the queue was paused before.
	Resume(ctx context.Context, queue domain.Queue) (wasPaused bool, err error)
}
