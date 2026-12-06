package domain

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Execution is one attempt to run a task (section 6.1).
type Execution struct {
	ID            kernel.ID
	TaskID        kernel.ID
	AttemptNumber int
	WorkerID      kernel.ID
	StartedAt     time.Time
	FinishedAt    *time.Time
	Outcome       string // empty while the attempt runs
	Error         string
}
