package ports

import (
	"context"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks/domain"
)

// KeyRecord is an idempotency key that protects a task until it expires.
type KeyRecord struct {
	ClientID  string
	Key       string
	BodyHash  string
	TaskID    kernel.ID
	ExpiresAt time.Time
}

// ExistingKey is a live key and the current state of its task.
type ExistingKey struct {
	BodyHash string
	TaskID   kernel.ID
	Status   domain.Status
}

// TaskRepository stores tasks and idempotency keys. It joins the transaction of the context.
type TaskRepository interface {
	Insert(ctx context.Context, task domain.Snapshot) error
	// FindKey returns the key of the client when it has not expired at now.
	FindKey(ctx context.Context, clientID, key string, now time.Time) (ExistingKey, bool, error)
	// ClaimKey stores the key, replacing an expired one. It returns false when the key is held.
	ClaimKey(ctx context.Context, record KeyRecord, now time.Time) (bool, error)
	// UpdateStatus stores the status, update time and finish time of a task.
	UpdateStatus(ctx context.Context, task domain.Snapshot) error
}

// OutboxWriter stores outbox events. It joins the transaction of the context.
type OutboxWriter interface {
	Add(ctx context.Context, event domain.OutboxEvent) error
}

// Transactor runs fn in one transaction, carried by the context it receives (ADR-0091).
type Transactor interface {
	WithinTransaction(ctx context.Context, fn func(context.Context) error) error
}

// ClaimedEvent is an outbox event with its task, locked by the transaction of the context.
type ClaimedEvent struct {
	Event domain.OutboxEvent
	Task  domain.Snapshot
}

// OutboxReader takes the events that the relay has to publish. It joins the transaction of the
// context, and the rows it returns stay locked until that transaction ends.
type OutboxReader interface {
	// ClaimEvents returns up to limit unpublished events, enqueue and cancel, with their tasks, oldest
	// first, skipping the ones that another relay holds.
	ClaimEvents(ctx context.Context, limit int) ([]ClaimedEvent, error)
	// MarkPublished records that the event was published at the given time.
	MarkPublished(ctx context.Context, eventID kernel.ID, at time.Time) error
}

// ScheduleReader takes the delayed tasks whose time has come. It joins the transaction of the
// context, and the rows it returns stay locked until that transaction ends.
type ScheduleReader interface {
	// ClaimDue returns up to limit tasks that are scheduled with process_at not after the given time,
	// oldest first, skipping the ones that another transaction holds.
	ClaimDue(ctx context.Context, at time.Time, limit int) ([]domain.Snapshot, error)
}

// AttemptRepository changes the task of a running attempt. Both join the transaction of the context.
type AttemptRepository interface {
	// GetForUpdate returns a task and locks it until the transaction ends.
	GetForUpdate(ctx context.Context, id kernel.ID) (domain.Snapshot, bool, error)
	// UpdateExecution stores the status, attempt count, result, references, last error and times.
	UpdateExecution(ctx context.Context, task domain.Snapshot) error
}

// DLQRepository reads and changes the tasks of the dead letter queue: the ones that are failed or
// dead. The methods that claim join the transaction of the context, and the tasks they return stay
// locked until it ends, skipping the ones that another transaction holds.
type DLQRepository interface {
	// ListDLQ returns at most filter.Limit tasks of the queue, from the newest to the oldest. A nil
	// status means failed and dead; the priority of the filter is not used.
	ListDLQ(ctx context.Context, filter TaskFilter) ([]domain.Summary, error)
	// ClaimDLQ returns the tasks of those identifiers that are in the queue.
	ClaimDLQ(ctx context.Context, ids []kernel.ID) ([]domain.Snapshot, error)
	// ClaimDLQByFilter returns up to limit tasks that fit the filter, the oldest first.
	ClaimDLQByFilter(ctx context.Context, filter TaskFilter, limit int) ([]domain.Snapshot, error)
	// CountDLQ returns how many tasks of the queue fit the filter.
	CountDLQ(ctx context.Context, filter TaskFilter) (int, error)
	// Exists reports whether the task is stored.
	Exists(ctx context.Context, id kernel.ID) (bool, error)
	// UpdateStatus stores the status, update time and finish time of a task.
	UpdateStatus(ctx context.Context, task domain.Snapshot) error
	// UpdateRetried stores the status, attempt count, update time and finish time of a retried task.
	UpdateRetried(ctx context.Context, task domain.Snapshot) error
}

// CancelRepository changes the task of a cancellation. All its methods join the transaction of the
// context.
type CancelRepository interface {
	// GetForUpdate returns a task and locks it until the transaction ends.
	GetForUpdate(ctx context.Context, id kernel.ID) (domain.Snapshot, bool, error)
	// UpdateStatus stores the status, update time and finish time of a task.
	UpdateStatus(ctx context.Context, task domain.Snapshot) error
	// UpdateCancelRequested stores the time of the request to cancel and the update time.
	UpdateCancelRequested(ctx context.Context, task domain.Snapshot) error
}
