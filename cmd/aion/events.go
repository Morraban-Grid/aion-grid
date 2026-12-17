package main

import (
	"context"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// The pieces below connect the real-time events (spec 034) to the modules that cause them, so that no module
// knows about the stream. Each publishes after the change was made, and a failure never reaches the caller
// (ADR-0123).

// eventAudit publishes task.status_changed for each audit entry of a task. Every transition of a task is
// audited in its own transaction, so the entry is the one place that sees them all. The event waits for the
// commit.
type eventAudit struct {
	audit.Repository
	events *platform.Events
}

func newEventAudit(inner audit.Repository, events *platform.Events) eventAudit {
	return eventAudit{Repository: inner, events: events}
}

// Append stores the entry and, for a task, publishes the event after the commit.
func (a eventAudit) Append(ctx context.Context, entry audit.Entry) error {
	if err := a.Repository.Append(ctx, entry); err != nil {
		return err
	}
	if entry.Entity == "task" {
		database.AfterCommit(ctx, func() {
			a.events.TaskStatusChanged(ctx, entry.EntityID, entry.FromState, entry.ToState)
		})
	}
	return nil
}

// eventRegistry publishes worker.updated when a worker is registered, changes its status or is marked lost. A
// heartbeat that keeps the status publishes nothing.
type eventRegistry struct {
	execution.WorkerRegistry
	events *platform.Events
}

func newEventRegistry(inner execution.WorkerRegistry, events *platform.Events) eventRegistry {
	return eventRegistry{WorkerRegistry: inner, events: events}
}

func (r eventRegistry) Register(ctx context.Context, worker execution.Worker) error {
	if err := r.WorkerRegistry.Register(ctx, worker); err != nil {
		return err
	}
	r.events.WorkerUpdated(ctx, worker.ID.String(), string(worker.Status))
	return nil
}

func (r eventRegistry) Beat(ctx context.Context, id kernel.ID, status execution.WorkerStatus, at time.Time,
	running int) (execution.WorkerStatus, bool, error) {
	previous, found, err := r.WorkerRegistry.Beat(ctx, id, status, at, running)
	if err == nil && found && previous != status {
		r.events.WorkerUpdated(ctx, id.String(), string(status))
	}
	return previous, found, err
}

func (r eventRegistry) SetStatus(ctx context.Context, id kernel.ID, status execution.WorkerStatus, at time.Time, running int) error {
	if err := r.WorkerRegistry.SetStatus(ctx, id, status, at, running); err != nil {
		return err
	}
	r.events.WorkerUpdated(ctx, id.String(), string(status))
	return nil
}

func (r eventRegistry) MarkLost(ctx context.Context, before time.Time) ([]execution.LostWorker, error) {
	lost, err := r.WorkerRegistry.MarkLost(ctx, before)
	for _, worker := range lost {
		r.events.WorkerUpdated(ctx, worker.ID.String(), string(execution.WorkerLost))
	}
	return lost, err
}

// queueNotifier publishes queue.stats with the fields of an item of GET /queues.
type queueNotifier struct{ events *platform.Events }

func (n queueNotifier) QueueChanged(ctx context.Context, stats execution.QueueStats) {
	n.events.QueueStats(ctx, map[string]any{
		"name": stats.Queue.String(), "runtime": stats.Queue.Runtime(), "priority": stats.Queue.Priority(),
		"weight": stats.Weight, "paused": stats.Paused,
		"depth": map[string]any{
			"pending": stats.Depth.Pending, "active": stats.Depth.Active, "scheduled": stats.Depth.Scheduled,
			"retry": stats.Depth.Retry, "archived": stats.Depth.Archived,
		},
		"processed_today": stats.ProcessedToday, "failed_today": stats.FailedToday,
		"latency_seconds": stats.Latency.Seconds(),
	})
}
