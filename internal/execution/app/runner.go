package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	// maxErrorBytes is the longest error text that is stored.
	maxErrorBytes = 4 << 10
	// saveTimeout bounds one change of the database, which a stop does not cancel.
	saveTimeout = 5 * time.Second
)

// Runner runs the handler of each delivered job and records the attempt (section 8.3).
type Runner struct {
	attempts ports.Attempts
	handlers ports.HandlerSet
	workerID kernel.ID
	logger   *slog.Logger

	mu       sync.Mutex
	draining bool
	running  sync.WaitGroup
	active   atomic.Int64  // attempts that run now, for the heartbeats
	abort    chan struct{} // closed when the running handlers have to be interrupted
}

// handlerMap is a fixed set of handlers.
type handlerMap map[string]ports.Handler

func (m handlerMap) Handler(taskType string) (ports.Handler, bool) {
	handler, found := m[taskType]
	return handler, found && handler != nil
}

// NewRunner returns a runner with the handlers of each task type.
func NewRunner(attempts ports.Attempts, handlers map[string]ports.Handler, workerID kernel.ID, logger *slog.Logger) *Runner {
	return NewRunnerWithHandlers(attempts, handlerMap(handlers), workerID, logger)
}

// NewRunnerWithHandlers returns a runner that asks a set for the handler of each job.
func NewRunnerWithHandlers(attempts ports.Attempts, handlers ports.HandlerSet, workerID kernel.ID, logger *slog.Logger) *Runner {
	return &Runner{
		attempts: attempts, handlers: handlers, workerID: workerID,
		logger: logger.With("worker_id", workerID.String()), abort: make(chan struct{}),
	}
}

// Running returns how many jobs the runner is working on. It takes no lock.
func (r *Runner) Running() int { return int(r.active.Load()) }

// Run runs one job. The context of the broker does not cancel the work: the timeout of the task and
// Drain do.
func (r *Runner) Run(ctx context.Context, delivery domain.Delivery) domain.Verdict {
	r.mu.Lock()
	if r.draining {
		r.mu.Unlock()
		return domain.VerdictRequeue
	}
	r.running.Add(1)
	r.mu.Unlock()
	r.active.Add(1)
	defer r.running.Done()
	defer r.active.Add(-1)

	ctx = context.WithoutCancel(ctx)
	logger := r.logger.With("task_id", delivery.TaskID, "trace_id", delivery.Trace)
	taskID, err := uuid.Parse(delivery.TaskID)
	if err != nil {
		logger.ErrorContext(ctx, "job dropped: its id is not the id of a task")
		return domain.VerdictDone
	}
	handler, known := r.handlers.Handler(delivery.Type)
	worker := r.workerID
	if delivery.WorkerID != (kernel.ID{}) {
		worker = delivery.WorkerID
	}

	var start domain.Start
	err = save(ctx, func(ctx context.Context) error {
		start, err = r.attempts.Begin(ctx, domain.BeginRequest{TaskID: taskID, WorkerID: worker, Runnable: known})
		return err
	})
	switch {
	case err != nil:
		logger.ErrorContext(ctx, "attempt could not start", "reason", err.Error())
		return domain.VerdictWait
	case start.Action == domain.ActionDrop:
		return domain.VerdictDone
	case start.Action == domain.ActionWait:
		if !known {
			logger.WarnContext(ctx, "job waits: there is no handler for its type", "type", delivery.Type)
		}
		return domain.VerdictWait
	}

	logger = logger.With("attempt", start.Input.Attempt)
	logger.InfoContext(ctx, "attempt started")
	ending := r.handle(ctx, handler, start, delivery.Cancelled, logger)
	if ending.Kind == domain.EndTimedOut {
		logger.WarnContext(ctx, "attempt timed out", "timeout", start.Timeout)
	}

	var next domain.Next
	err = save(ctx, func(ctx context.Context) error {
		next, err = r.attempts.Finish(ctx, start, ending)
		return err
	})
	if err != nil {
		logger.ErrorContext(ctx, "attempt could not be saved", "reason", err.Error())
		return domain.VerdictWait
	}
	if ending.Kind == domain.EndInterrupted {
		logger.InfoContext(ctx, "attempt interrupted: the task goes back to its queue")
	}
	if ending.Kind == domain.EndLost {
		logger.WarnContext(ctx, "attempt lost: its worker disappeared and the task goes back to its queue")
	}
	logger.InfoContext(ctx, "attempt finished", "succeeded", ending.Kind == domain.EndSucceeded)
	switch {
	case next == domain.NextDone:
		return domain.VerdictDone
	case ending.Kind == domain.EndInterrupted, ending.Kind == domain.EndLost:
		return domain.VerdictRequeue
	default:
		return domain.VerdictRetry
	}
}

func save(ctx context.Context, change func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, saveTimeout)
	defer cancel()
	return change(ctx)
}

// handle runs the handler until it returns, its time ends or the worker stops. A handler that
// ignores its context is left behind.
//
// A client that cancels the task closes cancelled: the context of the handler ends, and the runner keeps
// waiting for what the handler returns, up to its time. The stored request decides how the task ends
// (ADR-0112), so this only asks the handler to stop.
func (r *Runner) handle(ctx context.Context, handler ports.Handler, start domain.Start, cancelled <-chan struct{}, logger *slog.Logger) domain.Ending {
	timeout, cancelTimeout := context.WithTimeout(ctx, start.Timeout)
	defer cancelTimeout()
	ctx, cancel := context.WithCancel(timeout)
	defer cancel()
	done := make(chan domain.Ending, 1)
	go func() {
		defer func() {
			if value := recover(); value != nil {
				logger.ErrorContext(ctx, "handler panicked", "stack", string(debug.Stack()))
				done <- failed(fmt.Sprintf("panic: %v", value))
			}
		}()
		result, err := handler.Handle(ctx, start.Input)
		switch {
		case err == nil:
			done <- domain.Ending{Kind: domain.EndSucceeded, Result: result}
		case errors.Is(err, domain.ErrWorkerLost):
			done <- domain.Ending{Kind: domain.EndLost, Error: "the worker was lost"}
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			done <- timedOut(start.Timeout)
		case domain.IsPermanent(err):
			ending := failed(err.Error())
			ending.Kind = domain.EndRejected
			done <- ending
		default:
			done <- failed(err.Error())
		}
	}()
	for {
		select {
		case ending := <-done:
			return ending
		case <-r.abort:
			return domain.Ending{Kind: domain.EndInterrupted}
		case <-cancelled:
			logger.InfoContext(ctx, "handler asked to stop: the task was cancelled")
			cancel()
			cancelled = nil
		case <-timeout.Done():
			select {
			case ending := <-done:
				return ending
			default:
				return timedOut(start.Timeout)
			}
		}
	}
}

func timedOut(timeout time.Duration) domain.Ending {
	ending := failed(fmt.Sprintf("the attempt exceeded its timeout of %s", timeout))
	ending.Kind = domain.EndTimedOut
	return ending
}

// failed keeps what PostgreSQL can store of an error text: valid UTF-8 without NUL, up to 4 KiB.
func failed(message string) domain.Ending {
	message = strings.ReplaceAll(strings.ToValidUTF8(message, ""), "\x00", "")
	if len(message) > maxErrorBytes {
		cut := maxErrorBytes
		for !utf8.RuneStart(message[cut]) {
			cut--
		}
		message = message[:cut]
	}
	return domain.Ending{Kind: domain.EndFailed, Error: message}
}

// Drain stops accepting jobs and waits for the running ones. When ctx ends it interrupts them and
// waits until that is saved. Call it once.
func (r *Runner) Drain(ctx context.Context) {
	r.mu.Lock()
	r.draining = true
	r.mu.Unlock()
	done := make(chan struct{})
	go func() {
		r.running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		close(r.abort)
		<-done
	}
}
