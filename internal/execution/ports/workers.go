package ports

import (
	"context"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// WorkerRegistry stores the workers (ADR-0114).
type WorkerRegistry interface {
	// Register inserts the worker, or replaces its row when the id exists.
	Register(ctx context.Context, worker domain.Worker) error
	// Beat stores the time of a heartbeat, the number of running attempts and the status the worker
	// says it has, unless the row is stopped. It returns the status that the row had, and false when
	// there is no row.
	Beat(ctx context.Context, id kernel.ID, status domain.WorkerStatus, at time.Time, running int) (
		previous domain.WorkerStatus, found bool, err error)
	// SetStatus stores a status, the time and the number of running attempts.
	SetStatus(ctx context.Context, id kernel.ID, status domain.WorkerStatus, at time.Time, running int) error
	// MarkLost makes lost the active and draining workers whose last heartbeat is before the instant, and
	// returns them. A worker is returned once, however many callers run at the same time.
	MarkLost(ctx context.Context, before time.Time) ([]domain.LostWorker, error)
	// DeleteOlder deletes the lost and stopped workers whose last heartbeat is before the instant and
	// returns how many.
	DeleteOlder(ctx context.Context, before time.Time) (int, error)
}
