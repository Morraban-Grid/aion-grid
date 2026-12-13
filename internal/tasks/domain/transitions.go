package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// maxResultBytes is the largest result a task can store (FR-009).
const maxResultBytes = 64 * 1024

// Transition reports one change of state, so that it can be audited.
type Transition struct {
	From Status
	To   Status
	At   time.Time
}

// Publish moves a pending task to the queue, or leaves it scheduled until its time.
func (t *Task) Publish(now time.Time) (Transition, error) {
	if err := t.require("publish", StatusPending); err != nil {
		return Transition{}, err
	}
	if t.data.ProcessAt != nil && t.data.ProcessAt.After(now) {
		return t.move(StatusScheduled, now), nil
	}
	return t.move(StatusQueued, now), nil
}

// Release queues a scheduled task whose time has come.
func (t *Task) Release(now time.Time) (Transition, error) {
	if err := t.require("release", StatusScheduled); err != nil {
		return Transition{}, err
	}
	if t.data.ProcessAt != nil && t.data.ProcessAt.After(now) {
		return Transition{}, kernel.NewError(kernel.KindConflict, "cannot release a task before its process_at")
	}
	return t.move(StatusQueued, now), nil
}

// Start records that a worker picked up the task.
func (t *Task) Start(now time.Time) (Transition, error) {
	if err := t.require("start", StatusQueued); err != nil {
		return Transition{}, err
	}
	t.data.AttemptCount++
	return t.move(StatusRunning, now), nil
}

// Succeed finishes a running task with its optional result and references to stored objects.
func (t *Task) Succeed(result []byte, refs []string, now time.Time) (Transition, error) {
	if err := t.require("complete", StatusRunning); err != nil {
		return Transition{}, err
	}
	if fields := checkResult(result, refs); len(fields) > 0 {
		return Transition{}, kernel.InvalidInput("the result is not valid", fields...)
	}
	t.data.Result = bytes.Clone(result)
	t.data.ResultRefs = slices.Clone(refs)
	return t.move(StatusSucceeded, now), nil
}

func checkResult(result []byte, refs []string) []kernel.FieldError {
	var fields []kernel.FieldError
	switch {
	case len(result) > maxResultBytes:
		fields = append(fields, kernel.FieldError{Field: "result", Message: "must be at most 64 KiB"})
	case result != nil && !json.Valid(result):
		fields = append(fields, kernel.FieldError{Field: "result", Message: "must be valid JSON"})
	}
	if slices.ContainsFunc(refs, func(ref string) bool { return strings.TrimSpace(ref) == "" }) {
		fields = append(fields, kernel.FieldError{Field: "result_refs", Message: "must not be empty"})
	}
	return fields
}

// FailRetryable records a failure that may not happen again, such as a timeout. The task is dead
// when it has no retries left.
func (t *Task) FailRetryable(message string, now time.Time) (Transition, error) {
	if err := t.require("fail", StatusRunning); err != nil {
		return Transition{}, err
	}
	t.data.LastError = message
	if t.data.AttemptCount <= t.data.MaxRetries {
		return t.move(StatusRetrying, now), nil
	}
	return t.move(StatusDead, now), nil
}

// FailPermanent records a failure that retrying cannot fix.
func (t *Task) FailPermanent(message string, now time.Time) (Transition, error) {
	if err := t.require("fail", StatusRunning); err != nil {
		return Transition{}, err
	}
	t.data.LastError = message
	return t.move(StatusFailed, now), nil
}

// Requeue returns a running task to the queue after a shutdown or a lost worker. The attempt does
// not use up a retry.
func (t *Task) Requeue(now time.Time) (Transition, error) {
	if err := t.require("requeue", StatusRunning); err != nil {
		return Transition{}, err
	}
	t.data.AttemptCount = max(t.data.AttemptCount-1, 0)
	return t.move(StatusQueued, now), nil
}

// BackoffElapsed queues a retrying task again.
func (t *Task) BackoffElapsed(now time.Time) (Transition, error) {
	if err := t.require("queue again", StatusRetrying); err != nil {
		return Transition{}, err
	}
	return t.move(StatusQueued, now), nil
}

// Cancel cancels a task that is not running. A running task is cancelled by ConfirmCancellation.
func (t *Task) Cancel(now time.Time) (Transition, error) {
	if err := t.require("cancel", StatusPending, StatusScheduled, StatusQueued, StatusRetrying); err != nil {
		return Transition{}, err
	}
	return t.move(StatusCancelled, now), nil
}

// ConfirmCancellation records that the worker of a running task stopped as asked.
func (t *Task) ConfirmCancellation(now time.Time) (Transition, error) {
	if err := t.require("confirm the cancellation of", StatusRunning); err != nil {
		return Transition{}, err
	}
	return t.move(StatusCancelled, now), nil
}

// RequestCancellation stores that a client asked to cancel a running task. The state does not change:
// the task ends when its worker stops (ADR-0112).
func (t *Task) RequestCancellation(now time.Time) (Transition, error) {
	if err := t.require("request the cancellation of", StatusRunning); err != nil {
		return Transition{}, err
	}
	at := now.UTC()
	t.data.CancelRequestedAt = &at
	t.data.UpdatedAt = at
	return Transition{From: StatusRunning, To: StatusRunning, At: at}, nil
}

// RetryFromDLQ queues a failed or dead task again with all its retries (ADR-0085).
func (t *Task) RetryFromDLQ(now time.Time) (Transition, error) {
	if err := t.require("retry", StatusFailed, StatusDead); err != nil {
		return Transition{}, err
	}
	t.data.AttemptCount = 0
	return t.move(StatusQueued, now), nil
}

// Discard removes a failed or dead task from the DLQ by cancelling it (ADR-0084).
func (t *Task) Discard(now time.Time) (Transition, error) {
	if err := t.require("discard", StatusFailed, StatusDead); err != nil {
		return Transition{}, err
	}
	return t.move(StatusCancelled, now), nil
}

func (t *Task) require(action string, from ...Status) error {
	if slices.Contains(from, t.data.Status) {
		return nil
	}
	return kernel.NewError(kernel.KindConflict,
		fmt.Sprintf("cannot %s a task in state %s", action, t.data.Status))
}

// move is the only place where the state changes.
func (t *Task) move(to Status, now time.Time) Transition {
	at := now.UTC()
	transition := Transition{From: t.data.Status, To: to, At: at}
	t.data.Status = to
	t.data.UpdatedAt = at
	t.data.FinishedAt = nil
	if to.finished() {
		t.data.FinishedAt = &at
	}
	return transition
}
