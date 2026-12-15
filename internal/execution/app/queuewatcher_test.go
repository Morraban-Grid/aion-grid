package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

type recordingNotifier struct{ changed []domain.QueueStats }

func (n *recordingNotifier) QueueChanged(_ context.Context, stats domain.QueueStats) {
	n.changed = append(n.changed, stats)
}

type fakeQueueLister struct{ stats []domain.QueueStats }

func (f *fakeQueueLister) List(context.Context) ([]domain.QueueStats, error) { return f.stats, nil }

func eight() []domain.QueueStats {
	var all []domain.QueueStats
	for _, queue := range domain.AllQueues() {
		all = append(all, domain.QueueStats{Queue: queue, Weight: 1})
	}
	return all
}

// AC-034-04
func TestAC_034_04_TheFirstRoundPublishesEightQueuesAndAQuietRoundNone(t *testing.T) {
	lister, notifier := &fakeQueueLister{stats: eight()}, &recordingNotifier{}
	watcher := app.NewQueueWatcher(lister, notifier)

	taken, err := watcher.DispatchBatch(context.Background(), 100)
	require.NoError(t, err)
	assert.Zero(t, taken, "the relay waits its poll time after each round")
	assert.Len(t, notifier.changed, 8)

	notifier.changed = nil
	_, err = watcher.DispatchBatch(context.Background(), 100)
	require.NoError(t, err)
	assert.Empty(t, notifier.changed)
}

// AC-034-04
func TestAC_034_04_OnlyTheQueuesThatChangedArePublished(t *testing.T) {
	lister, notifier := &fakeQueueLister{stats: eight()}, &recordingNotifier{}
	watcher := app.NewQueueWatcher(lister, notifier)
	_, _ = watcher.DispatchBatch(context.Background(), 1)
	notifier.changed = nil

	lister.stats = eight()
	lister.stats[2].Depth.Pending = 3
	lister.stats[5].Paused = true
	_, _ = watcher.DispatchBatch(context.Background(), 1)

	require.Len(t, notifier.changed, 2)
	assert.Equal(t, lister.stats[2].Queue, notifier.changed[0].Queue)
	assert.Equal(t, lister.stats[5].Queue, notifier.changed[1].Queue)
}

// AC-034-04
func TestAC_034_04_TheGrowingLatencyAloneIsNotAChange(t *testing.T) {
	lister, notifier := &fakeQueueLister{stats: eight()}, &recordingNotifier{}
	watcher := app.NewQueueWatcher(lister, notifier)
	_, _ = watcher.DispatchBatch(context.Background(), 1)
	notifier.changed = nil

	lister.stats = eight()
	lister.stats[0].Latency = 7 * time.Second
	_, _ = watcher.DispatchBatch(context.Background(), 1)

	assert.Empty(t, notifier.changed)
}
