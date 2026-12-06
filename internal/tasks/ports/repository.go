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
}

// OutboxWriter stores outbox events. It joins the transaction of the context.
type OutboxWriter interface {
	Add(ctx context.Context, event domain.OutboxEvent) error
}

// Transactor runs fn in one transaction, carried by the context it receives (ADR-0091).
type Transactor interface {
	WithinTransaction(ctx context.Context, fn func(context.Context) error) error
}
