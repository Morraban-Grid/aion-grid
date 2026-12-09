package domain

import "github.com/Morraban-Grid/aion-grid/internal/shared/kernel"

// Errors of the broker. Compare them with errors.Is.
var (
	// ErrAlreadyEnqueued says that the task is already in the broker.
	ErrAlreadyEnqueued = kernel.NewError(kernel.KindConflict, "the task is already in the broker")
	// ErrActive says that the task is running and cannot be removed.
	ErrActive = kernel.NewError(kernel.KindConflict, "the task is running")
)
