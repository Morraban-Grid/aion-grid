package app

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
	"github.com/Morraban-Grid/aion-grid/internal/execution/ports"
)

// Auditor records the entries of the audit log.
type Auditor interface {
	Record(ctx context.Context, entry audit.Entry) error
}

// QueuesConfig is what Queues needs.
type QueuesConfig struct {
	Control ports.QueueControl
	Audit   Auditor
	Weights domain.Weights
}

// Queues shows and pauses the queues of the broker.
type Queues struct{ config QueuesConfig }

// NewQueues returns the use cases of the queues.
func NewQueues(config QueuesConfig) *Queues { return &Queues{config: config} }

// List returns the stats of the eight queues in their fixed order.
func (q *Queues) List(ctx context.Context) ([]domain.QueueStats, error) {
	all := domain.AllQueues()
	stats := make([]domain.QueueStats, 0, len(all))
	for _, queue := range all {
		one, err := q.stats(ctx, queue)
		if err != nil {
			return nil, err
		}
		stats = append(stats, one)
	}
	return stats, nil
}

// Pause stops the workers from taking tasks of the queue. Pausing a paused queue is allowed. The entry of the
// audit log is written after the change; if that fails the queue stays as it is (ADR-0120).
func (q *Queues) Pause(ctx context.Context, name, actor string) (domain.QueueStats, error) {
	return q.change(ctx, name, actor, "pause", q.config.Control.Pause, true)
}

// Resume lets the workers take tasks of the queue again.
func (q *Queues) Resume(ctx context.Context, name, actor string) (domain.QueueStats, error) {
	return q.change(ctx, name, actor, "resume", q.config.Control.Resume, false)
}

func (q *Queues) change(ctx context.Context, name, actor, action string,
	apply func(context.Context, domain.Queue) (bool, error), paused bool) (domain.QueueStats, error) {
	queue, err := domain.ParseQueue(name)
	if err != nil {
		return domain.QueueStats{}, err
	}
	was, err := apply(ctx, queue)
	if err != nil {
		return domain.QueueStats{}, err
	}
	if err := q.config.Audit.Record(ctx, audit.Entry{
		Entity: "queue", EntityID: queue.String(), Action: action,
		FromState: stateName(was), ToState: stateName(paused), Actor: actor,
	}); err != nil {
		return domain.QueueStats{}, err
	}
	return q.stats(ctx, queue)
}

func (q *Queues) stats(ctx context.Context, queue domain.Queue) (domain.QueueStats, error) {
	state, err := q.config.Control.State(ctx, queue)
	if err != nil {
		return domain.QueueStats{}, err
	}
	return domain.QueueStats{Queue: queue, Weight: q.config.Weights.Of(queue.Priority()), QueueState: state}, nil
}

func stateName(paused bool) string {
	if paused {
		return "paused"
	}
	return "active"
}
