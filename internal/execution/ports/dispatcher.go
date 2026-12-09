package ports

import "context"

// Dispatcher publishes the tasks that wait in the outbox. The tasks module provides it.
type Dispatcher interface {
	// DispatchBatch publishes up to limit tasks and returns how many events it took.
	DispatchBatch(ctx context.Context, limit int) (taken int, err error)
}
