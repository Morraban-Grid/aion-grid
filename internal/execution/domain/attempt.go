package domain

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Outcomes of an execution (section 6.1).
const (
	OutcomeSucceeded      = "succeeded"
	OutcomeRetryableError = "retryable_error"
	OutcomePermanentError = "permanent_error"
	OutcomeLost           = "lost"
	OutcomeTimeout        = "timeout"
	OutcomeRequeued       = "requeued"
	OutcomeCancelled      = "cancelled"
)

// Delivery is a job that the broker hands to a worker.
type Delivery struct {
	TaskID string
	Type   string
	Trace  string
	// Cancelled is closed when a client asked to cancel the task. It may be nil.
	Cancelled <-chan struct{}
	// WorkerID names the worker that runs the job when it is not the process that took it, as the Python
	// workers of the gateway. The zero value means the runner's own id (ADR-0128).
	WorkerID kernel.ID
}

// Verdict tells the broker what to do with a delivered job.
type Verdict int

const (
	// VerdictDone removes the job: there is nothing else to run.
	VerdictDone Verdict = iota
	// VerdictRetry delivers it again later, and it counts as a failure.
	VerdictRetry
	// VerdictWait delivers it again after a short delay, without counting.
	VerdictWait
	// VerdictRequeue delivers it again at once, without counting.
	VerdictRequeue
)

// Input is what a handler receives.
type Input struct {
	TaskID  kernel.ID
	Type    string
	Payload []byte
	Attempt int // from 1
}

// Result is what a handler produced: JSON and references to stored objects, both optional.
type Result struct {
	JSON []byte
	Refs []string
}

// BeginRequest asks to start an attempt.
type BeginRequest struct {
	TaskID   kernel.ID
	WorkerID kernel.ID
	// Runnable says that the worker has a handler for the type of the job.
	Runnable bool
}

// Action says what to do with a job before running it.
type Action int

const (
	// ActionRun runs the handler.
	ActionRun Action = iota
	// ActionDrop removes the job: the task is finished or does not exist.
	ActionDrop
	// ActionWait leaves the job for later without changing the task.
	ActionWait
)

// Start is the answer to a BeginRequest. Only ActionRun fills the other fields.
type Start struct {
	Action      Action
	ExecutionID kernel.ID
	Input       Input
	Timeout     time.Duration
}

// EndingKind says how an attempt ended.
type EndingKind int

const (
	// EndSucceeded says that the handler returned a result.
	EndSucceeded EndingKind = iota
	// EndFailed says that it returned an error or panicked.
	EndFailed
	// EndInterrupted says that the worker stopped before the handler did.
	EndInterrupted
	// EndRejected says that the handler returned a permanent error.
	EndRejected
	// EndTimedOut says that it ran out of time. It is a retryable failure (FR-023).
	EndTimedOut
	// EndLost says that the worker that ran it disappeared. The task goes back to its queue without
	// spending a retry (ADR-0128).
	EndLost
)

// Ending is how an attempt ended.
type Ending struct {
	Kind   EndingKind
	Result Result
	Error  string
}

// Next says what follows a saved ending.
type Next int

const (
	// NextDone says that the task will not run again from this job.
	NextDone Next = iota
	// NextRetry says that it will.
	NextRetry
)
