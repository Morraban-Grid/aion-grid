package domain

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Job is what the broker needs to run a task: where, what and how.
type Job struct {
	// TaskID is the id of the task in Aion; the broker uses it as its own (ADR-0099).
	TaskID string
	// Type is the task type, such as chaos.run, which a worker routes by.
	Type  string
	Queue Queue
	// Payload is the JSON of the task, carried as it is.
	Payload []byte
	// Trace is the trace context to continue in the worker; it may be empty.
	Trace string
	// Timeout bounds one attempt.
	Timeout time.Duration
	// MaxRetry is how many times a failed attempt is repeated.
	MaxRetry int
	// ProcessAt is when the task may run; zero or a past time means now.
	ProcessAt time.Time
}

// Validate refuses a job that the broker cannot run.
func (j Job) Validate() error {
	var fields []kernel.FieldError
	add := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	if j.TaskID == "" {
		add("task_id", "is required")
	}
	if j.Type == "" {
		add("type", "is required")
	}
	if j.Queue.String() == "" {
		add("queue", "is required")
	}
	if len(j.Payload) == 0 {
		add("payload", "is required")
	}
	if j.Timeout <= 0 {
		add("timeout", "has to be more than zero")
	}
	if j.MaxRetry < 0 {
		add("max_retry", "cannot be negative")
	}
	if len(fields) > 0 {
		return kernel.InvalidInput("the job cannot be published", fields...)
	}
	return nil
}
