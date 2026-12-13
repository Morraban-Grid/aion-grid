package domain

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// NewTaskParams is the data a task is created from. Defaults are already applied.
type NewTaskParams struct {
	Type           string
	ClientID       string
	Priority       Priority
	Payload        []byte
	ProcessAt      *time.Time
	Timeout        time.Duration
	MaxRetries     int
	IdempotencyKey string
	TraceID        string
}

// Snapshot is a copy of all the data of a task (section 6.1).
type Snapshot struct {
	ID             kernel.ID
	Type           string
	ClientID       string
	Priority       Priority
	Status         Status
	Payload        []byte
	ProcessAt      *time.Time
	Timeout        time.Duration
	MaxRetries     int
	AttemptCount   int
	Result         []byte
	ResultRefs     []string
	LastError      string
	IdempotencyKey string
	TraceID        string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	FinishedAt     *time.Time
	// CancelRequestedAt is when a client asked to cancel the task while it was running (ADR-0112).
	CancelRequestedAt *time.Time
}

// Task is the task aggregate. Its state only changes through its transitions.
type Task struct {
	data Snapshot
}

// NewTask returns a pending task, or an invalid input error naming every wrong field.
func NewTask(params NewTaskParams, ids kernel.IDGenerator, clock kernel.Clock) (*Task, error) {
	if fields := params.check(); len(fields) > 0 {
		return nil, kernel.InvalidInput("the task is not valid", fields...)
	}
	now := clock.Now().UTC()
	return &Task{data: Snapshot{
		ID:             ids.NewID(),
		Type:           params.Type,
		ClientID:       params.ClientID,
		Priority:       params.Priority,
		Status:         StatusPending,
		Payload:        bytes.Clone(params.Payload),
		ProcessAt:      utcCopy(params.ProcessAt),
		Timeout:        params.Timeout,
		MaxRetries:     params.MaxRetries,
		IdempotencyKey: params.IdempotencyKey,
		TraceID:        params.TraceID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}}, nil
}

func (p NewTaskParams) check() []kernel.FieldError {
	var fields []kernel.FieldError
	wrong := func(field, message string) {
		fields = append(fields, kernel.FieldError{Field: field, Message: message})
	}
	if strings.TrimSpace(p.Type) == "" {
		wrong("type", "is required")
	}
	if strings.TrimSpace(p.ClientID) == "" {
		wrong("client_id", "is required")
	}
	if !p.Priority.Valid() {
		wrong("priority", "must be critical, high, default or low")
	}
	if !wholeSeconds(p.Timeout) {
		wrong("timeout_seconds", "must be a positive number of whole seconds")
	}
	if p.MaxRetries < 0 {
		wrong("max_retries", "must not be negative")
	}
	if !json.Valid(p.Payload) {
		wrong("payload", "must be valid JSON")
	}
	return fields
}

// Restore returns the task of a stored snapshot, so that its transitions can go on from its state.
// It trusts the data: the repository only gives back what was stored.
func Restore(snapshot Snapshot) *Task {
	return &Task{data: (&Task{data: snapshot}).Snapshot()}
}

// Status returns the current state.
func (t *Task) Status() Status { return t.data.Status }

// Snapshot returns a copy of the task data. Changing it does not change the task.
func (t *Task) Snapshot() Snapshot {
	snapshot := t.data
	snapshot.Payload = bytes.Clone(snapshot.Payload)
	snapshot.ProcessAt = utcCopy(snapshot.ProcessAt)
	snapshot.Result = bytes.Clone(snapshot.Result)
	snapshot.ResultRefs = slices.Clone(snapshot.ResultRefs)
	snapshot.FinishedAt = utcCopy(snapshot.FinishedAt)
	snapshot.CancelRequestedAt = utcCopy(snapshot.CancelRequestedAt)
	return snapshot
}

func utcCopy(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	utc := at.UTC()
	return &utc
}
