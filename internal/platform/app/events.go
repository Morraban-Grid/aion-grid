package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Events publishes the events of the real-time stream. An event is a best-effort notification: a failure is
// logged and never reaches the operation that caused it (ADR-0123).
type Events struct {
	publisher ports.EventPublisher
	clock     kernel.Clock
	timeout   time.Duration
	log       *slog.Logger
}

// NewEvents returns a publisher that waits at most timeout for Redis.
func NewEvents(publisher ports.EventPublisher, clock kernel.Clock, timeout time.Duration, log *slog.Logger) *Events {
	return &Events{publisher: publisher, clock: clock, timeout: timeout, log: log}
}

// TaskStatusChanged publishes that a task changed its status.
func (e *Events) TaskStatusChanged(ctx context.Context, taskID, from, to string) {
	e.Publish(ctx, domain.TaskStatusChanged(e.clock.Now(), taskID, from, to))
}

// WorkerUpdated publishes that a worker changed its status.
func (e *Events) WorkerUpdated(ctx context.Context, workerID, status string) {
	e.Publish(ctx, domain.WorkerUpdated(e.clock.Now(), workerID, status))
}

// QueueStats publishes the new numbers of a queue.
func (e *Events) QueueStats(ctx context.Context, fields map[string]any) {
	e.Publish(ctx, domain.QueueStats(e.clock.Now(), fields))
}

// Publish sends the event. It ends when ctx ends only for the values it carries: the request that caused the
// event may be over, and the event is still sent.
func (e *Events) Publish(ctx context.Context, event domain.Event) {
	payload, err := event.Encode()
	if err != nil {
		e.log.WarnContext(ctx, "event publish failed", "type", string(event.Type), "error", err.Error())
		return
	}
	send, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.timeout)
	defer cancel()
	if err := e.publisher.Publish(send, payload); err != nil {
		// Only the type: the content of an event is not logged.
		e.log.WarnContext(ctx, "event publish failed", "type", string(event.Type), "error", err.Error())
	}
}
