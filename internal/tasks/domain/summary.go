package domain

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Summary is a task as a list shows it: without payload and result, which can be large.
type Summary struct {
	ID           kernel.ID
	Type         string
	Status       Status
	Priority     Priority
	AttemptCount int
	LastError    string
	ProcessAt    *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	FinishedAt   *time.Time
}
