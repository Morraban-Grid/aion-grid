package domain

// Status is one of the 9 states of a task (section 6.2, ADR-0058).
type Status string

// The task states.
const (
	StatusPending   Status = "pending"
	StatusScheduled Status = "scheduled"
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusRetrying  Status = "retrying"
	StatusFailed    Status = "failed"
	StatusDead      Status = "dead"
	StatusCancelled Status = "cancelled"
)

// finished reports whether a task in this state has a finish time. A failed or dead task can still
// be retried or discarded.
func (s Status) finished() bool {
	switch s {
	case StatusSucceeded, StatusFailed, StatusDead, StatusCancelled:
		return true
	default:
		return false
	}
}

// Priority says how soon a task should run.
type Priority string

// The task priorities.
const (
	PriorityCritical Priority = "critical"
	PriorityHigh     Priority = "high"
	PriorityDefault  Priority = "default"
	PriorityLow      Priority = "low"
)

// Valid reports whether p is one of the four priorities.
func (p Priority) Valid() bool {
	switch p {
	case PriorityCritical, PriorityHigh, PriorityDefault, PriorityLow:
		return true
	default:
		return false
	}
}

// Valid reports whether s is one of the 9 states.
func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusScheduled, StatusQueued, StatusRunning, StatusSucceeded,
		StatusRetrying, StatusFailed, StatusDead, StatusCancelled:
		return true
	default:
		return false
	}
}
