package app

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// QueueLister reads the stats of the eight queues.
type QueueLister interface {
	List(ctx context.Context) ([]domain.QueueStats, error)
}

// QueueNotifier is told about the queues whose stats changed (ADR-0123).
type QueueNotifier interface {
	QueueChanged(ctx context.Context, stats domain.QueueStats)
}

// QueueWatcher compares the queues with what it saw in its last round and tells what changed. Run by a relay,
// it does one round for each poll. The first round tells about every queue.
type QueueWatcher struct {
	lister   QueueLister
	notifier QueueNotifier
	last     map[domain.Queue]domain.QueueStats
}

// NewQueueWatcher returns a watcher.
func NewQueueWatcher(lister QueueLister, notifier QueueNotifier) *QueueWatcher {
	return &QueueWatcher{lister: lister, notifier: notifier, last: map[domain.Queue]domain.QueueStats{}}
}

// DispatchBatch does one round. It takes nothing, so the relay waits its poll time after each round.
func (w *QueueWatcher) DispatchBatch(ctx context.Context, _ int) (int, error) {
	stats, err := w.lister.List(ctx)
	if err != nil {
		return 0, err
	}
	for _, current := range stats {
		before, seen := w.last[current.Queue]
		// The latency of a queue with a backlog grows all the time: alone, it is not a change.
		same := before
		same.Latency = current.Latency
		if seen && same == current {
			continue
		}
		w.last[current.Queue] = current
		w.notifier.QueueChanged(ctx, current)
	}
	return 0, nil
}
