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

// WorkerPosition is where a page of workers continues: after the worker with this start time and id.
type WorkerPosition struct {
	StartedAt time.Time
	ID        kernel.ID
}

// WorkerLister reads the workers for the API (ADR-0122).
type WorkerLister interface {
	// List returns up to limit workers that match the filter, newest start first, after the position.
	List(ctx context.Context, filter domain.WorkerFilter, after *WorkerPosition, limit int) ([]domain.Worker, error)
}
