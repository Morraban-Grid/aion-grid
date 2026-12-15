package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

type recordedPublisher struct {
	mu       sync.Mutex
	payloads []map[string]any
}

func (p *recordedPublisher) Publish(_ context.Context, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var event map[string]any
	if err := json.Unmarshal(payload, &event); err != nil {
		return err
	}
	p.payloads = append(p.payloads, event)
	return nil
}

func (p *recordedPublisher) types() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var types []string
	for _, event := range p.payloads {
		types = append(types, event["type"].(string))
	}
	return types
}

func (p *recordedPublisher) data(i int) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.payloads[i]["data"].(map[string]any)
}

func newTestEvents() (*platform.Events, *recordedPublisher) {
	publisher := &recordedPublisher{}
	return platform.NewEvents(publisher, kerneltest.NewClock(time.Now()), slog.New(slog.DiscardHandler)), publisher
}

type fakeAuditRepository struct{ err error }

func (f fakeAuditRepository) Append(context.Context, audit.Entry) error { return f.err }

// AC-034-02, AC-034-14
func TestAC_034_02_ATaskEntryBecomesATaskEvent(t *testing.T) {
	events, publisher := newTestEvents()
	repository := newEventAudit(fakeAuditRepository{}, events)

	require.NoError(t, repository.Append(context.Background(), audit.Entry{
		Entity: "task", EntityID: "t-1", Action: "submit", ToState: "pending", Actor: "client-secret-name", Reason: "because",
	}))
	require.NoError(t, repository.Append(context.Background(), audit.Entry{
		Entity: "task", EntityID: "t-1", Action: "release", FromState: "pending", ToState: "queued",
	}))

	assert.Equal(t, []string{"task.status_changed", "task.status_changed"}, publisher.types())
	assert.Equal(t, map[string]any{"task_id": "t-1", "from": "", "to": "pending"}, publisher.data(0))
	assert.Equal(t, map[string]any{"task_id": "t-1", "from": "pending", "to": "queued"}, publisher.data(1))
}

// AC-034-02
func TestAC_034_02_OtherEntitiesAndFailedAppendsPublishNothing(t *testing.T) {
	events, publisher := newTestEvents()

	require.NoError(t, newEventAudit(fakeAuditRepository{}, events).Append(context.Background(),
		audit.Entry{Entity: "schedule", EntityID: "s", ToState: "active"}))
	require.NoError(t, newEventAudit(fakeAuditRepository{}, events).Append(context.Background(),
		audit.Entry{Entity: "queue", EntityID: "go.low", ToState: "paused"}))
	failing := errors.New("db down")
	require.ErrorIs(t, newEventAudit(fakeAuditRepository{err: failing}, events).Append(context.Background(),
		audit.Entry{Entity: "task", EntityID: "t", ToState: "queued"}), failing)

	assert.Empty(t, publisher.types())
}

type fakeRegistry struct {
	previous execution.WorkerStatus
	found    bool
	lost     []execution.LostWorker
	err      error
}

func (f fakeRegistry) Register(context.Context, execution.Worker) error { return f.err }
func (f fakeRegistry) Beat(context.Context, kernel.ID, execution.WorkerStatus, time.Time, int) (execution.WorkerStatus, bool, error) {
	return f.previous, f.found, f.err
}
func (f fakeRegistry) SetStatus(context.Context, kernel.ID, execution.WorkerStatus, time.Time, int) error {
	return f.err
}
func (f fakeRegistry) MarkLost(context.Context, time.Time) ([]execution.LostWorker, error) {
	return f.lost, f.err
}
func (f fakeRegistry) DeleteOlder(context.Context, time.Time) (int, error) { return 0, f.err }

// AC-034-03
func TestAC_034_03_WorkerChangesBecomeWorkerEvents(t *testing.T) {
	events, publisher := newTestEvents()
	id := kernel.UUIDv7Generator{}.NewID()
	other := kernel.UUIDv7Generator{}.NewID()
	ctx := context.Background()

	registry := newEventRegistry(fakeRegistry{lost: []execution.LostWorker{{ID: id}, {ID: other}}}, events)
	require.NoError(t, registry.Register(ctx, execution.Worker{ID: id, Status: execution.WorkerActive}))
	require.NoError(t, registry.SetStatus(ctx, id, execution.WorkerDraining, time.Now(), 0))
	lost, err := registry.MarkLost(ctx, time.Now())
	require.NoError(t, err)
	assert.Len(t, lost, 2)

	assert.Equal(t, []string{"worker.updated", "worker.updated", "worker.updated", "worker.updated"}, publisher.types())
	assert.Equal(t, map[string]any{"worker_id": id.String(), "status": "active"}, publisher.data(0))
	assert.Equal(t, map[string]any{"worker_id": id.String(), "status": "draining"}, publisher.data(1))
	assert.Equal(t, map[string]any{"worker_id": id.String(), "status": "lost"}, publisher.data(2))
	assert.Equal(t, other.String(), publisher.data(3)["worker_id"])
}

// AC-034-03
func TestAC_034_03_AHeartbeatThatKeepsTheStatusPublishesNothing(t *testing.T) {
	events, publisher := newTestEvents()
	ctx, id := context.Background(), kernel.UUIDv7Generator{}.NewID()

	same := newEventRegistry(fakeRegistry{previous: execution.WorkerActive, found: true}, events)
	_, _, err := same.Beat(ctx, id, execution.WorkerActive, time.Now(), 1)
	require.NoError(t, err)
	assert.Empty(t, publisher.types())

	back := newEventRegistry(fakeRegistry{previous: execution.WorkerLost, found: true}, events)
	_, _, err = back.Beat(ctx, id, execution.WorkerActive, time.Now(), 1)
	require.NoError(t, err)
	assert.Equal(t, []string{"worker.updated"}, publisher.types())
	assert.Equal(t, "active", publisher.data(0)["status"])

	gone := newEventRegistry(fakeRegistry{found: false}, events)
	_, _, _ = gone.Beat(ctx, id, execution.WorkerActive, time.Now(), 1)
	failing := newEventRegistry(fakeRegistry{err: errors.New("db"), found: true, previous: execution.WorkerLost}, events)
	_, _, _ = failing.Beat(ctx, id, execution.WorkerActive, time.Now(), 1)
	_ = failing.Register(ctx, execution.Worker{ID: id})
	assert.Len(t, publisher.types(), 1, "a missing row and a failed write publish nothing")
}

// AC-034-04
func TestAC_034_04_TheQueueEventHasTheFieldsOfTheQueueList(t *testing.T) {
	events, publisher := newTestEvents()
	queue, err := execution.NewQueue("go", "high")
	require.NoError(t, err)
	stats := execution.QueueStats{Queue: queue, Weight: 4}
	stats.Paused = true
	stats.Depth.Pending = 3
	stats.ProcessedToday = 9
	stats.Latency = 1500 * time.Millisecond

	queueNotifier{events: events}.QueueChanged(context.Background(), stats)

	assert.Equal(t, []string{"queue.stats"}, publisher.types())
	assert.Equal(t, map[string]any{
		"name": "go.high", "runtime": "go", "priority": "high", "weight": float64(4), "paused": true,
		"depth":           map[string]any{"pending": float64(3), "active": float64(0), "scheduled": float64(0), "retry": float64(0), "archived": float64(0)},
		"processed_today": float64(9), "failed_today": float64(0), "latency_seconds": 1.5,
	}, publisher.data(0))
}
