package domain

import "github.com/Morraban-Grid/aion-grid/internal/shared/kernel"

// Errors of the broker. Compare them with errors.Is.
var (
	// ErrAlreadyEnqueued says that the task is already in the broker.
	ErrAlreadyEnqueued = kernel.NewError(kernel.KindConflict, "the task is already in the broker")
	// ErrActive says that the task is running and cannot be removed.
	ErrActive = kernel.NewError(kernel.KindConflict, "the task is running")
)

// Errors of the gateway (ADR-0128).
var (
	// ErrNoWorker says that no connected worker can take a job of the type right now.
	ErrNoWorker = kernel.NewError(kernel.KindUnavailable, "no worker can take the job")
	// ErrWorkerLost says that the worker of a job disconnected or stopped answering.
	ErrWorkerLost = kernel.NewError(kernel.KindUnavailable, "the worker was lost")
)
