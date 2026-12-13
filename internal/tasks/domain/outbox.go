package domain

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// OutboxKind says what the broker has to do with a task.
type OutboxKind string

const (
	// OutboxEnqueue puts a task in its queue.
	OutboxEnqueue OutboxKind = "enqueue"
	// OutboxCancel takes a cancelled task out of its queue, or tells the worker to stop a running one.
	OutboxCancel OutboxKind = "cancel"
)

// OutboxEvent is an instruction for the broker, stored with the change that caused it (ADR-0011).
type OutboxEvent struct {
	ID        kernel.ID
	TaskID    kernel.ID
	Kind      OutboxKind
	CreatedAt time.Time
}
