// Package ports holds what the scheduling module needs from outside.
package ports

import (
	"context"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/scheduling/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Position is where a page of schedules starts: after the schedule with this name and ID.
type Position struct {
	Name string
	ID   kernel.ID
}

// ScheduleRepository stores the schedules. It joins the transaction of the context.
type ScheduleRepository interface {
	// Insert stores a schedule. A name in use is a conflict.
	Insert(ctx context.Context, schedule domain.Schedule) error
	// Get returns a schedule, or a not found error.
	Get(ctx context.Context, id kernel.ID) (domain.Schedule, error)
	// GetForUpdate is Get that locks the schedule until the transaction ends.
	GetForUpdate(ctx context.Context, id kernel.ID) (domain.Schedule, error)
	// List returns up to limit schedules ordered by name and ID, after the position when there is one.
	List(ctx context.Context, after *Position, limit int) ([]domain.Schedule, error)
	// Update stores a changed schedule. A name in use is a conflict.
	Update(ctx context.Context, schedule domain.Schedule) error
	// Delete removes a schedule and reports whether there was one.
	Delete(ctx context.Context, id kernel.ID) (bool, error)
	// ClaimDue returns up to limit schedules whose tick has come, locked until the transaction ends.
	ClaimDue(ctx context.Context, now time.Time, limit int) ([]domain.Schedule, error)
}

// Transactor runs a function in one transaction.
type Transactor interface {
	WithinTransaction(ctx context.Context, fn func(context.Context) error) error
}

// Calendar knows the ticks of a cron expression.
type Calendar interface {
	// Validate returns the problems of an expression and a time zone.
	Validate(expr, zone string) []kernel.FieldError
	// Next returns the first tick after the instant.
	Next(expr, zone string, after time.Time) (time.Time, error)
}

// LeaderLock decides which scheduler fires the ticks.
type LeaderLock interface {
	// Acquire takes the lock if it is free, or checks that the held one is alive. It reports whether
	// this scheduler is the leader.
	Acquire(ctx context.Context) (bool, error)
	// Release gives the lock up.
	Release(ctx context.Context) error
}

// TaskRequest is a task that a tick creates.
type TaskRequest struct {
	ClientID string
	Type     string
	Payload  []byte
	Priority string
	Key      string
	BodyHash string
}

// TaskSubmitter creates tasks as a submission does. The tasks module provides it.
type TaskSubmitter interface {
	// Check returns an invalid input error naming every problem of a task, or nil.
	Check(taskType string, payload []byte, priority string) error
	// Submit checks and creates the task, in the transaction of the context when there is one, and returns its ID.
	Submit(ctx context.Context, request TaskRequest) (string, error)
}
