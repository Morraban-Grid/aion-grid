package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel/kerneltest"
)

type fakePublisher struct {
	mu       sync.Mutex
	messages [][]byte
	err      error
	slow     bool
	deadline bool
}

func (f *fakePublisher) Publish(ctx context.Context, payload []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, f.deadline = ctx.Deadline()
	if f.slow {
		<-ctx.Done()
		return ctx.Err()
	}
	if f.err != nil {
		return f.err
	}
	f.messages = append(f.messages, payload)
	return nil
}

func TestAC_034_01_PublishesTheEncodedEvent(t *testing.T) {
	publisher := &fakePublisher{}
	clock := kerneltest.NewClock(time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	events := app.NewEvents(publisher, clock, time.Second, slog.New(slog.DiscardHandler))

	events.TaskStatusChanged(context.Background(), "t-1", "", "pending")
	events.WorkerUpdated(context.Background(), "w-1", "active")
	events.QueueStats(context.Background(), map[string]any{"name": "go.low"})

	require.Len(t, publisher.messages, 3)
	var first map[string]any
	require.NoError(t, json.Unmarshal(publisher.messages[0], &first))
	assert.Equal(t, "task.status_changed", first["type"])
	assert.Equal(t, "2026-12-14T10:00:00Z", first["at"])
	assert.True(t, publisher.deadline, "the publication has a timeout")
}

// AC-034-05
func TestAC_034_05_AFailureIsLoggedWithoutTheContentAndNotReturned(t *testing.T) {
	var logs bytes.Buffer
	publisher := &fakePublisher{err: errors.New("redis is down")}
	events := app.NewEvents(publisher, kerneltest.NewClock(time.Now()), time.Second, slog.New(slog.NewJSONHandler(&logs, nil)))

	events.TaskStatusChanged(context.Background(), "t-secret-id", "a", "b")

	assert.Contains(t, logs.String(), "event publish failed")
	assert.Contains(t, logs.String(), "task.status_changed")
	assert.Contains(t, logs.String(), "redis is down")
	assert.NotContains(t, logs.String(), "t-secret-id")
}

// AC-034-05
func TestAC_034_05_APublicationThatHangsEndsAtTheTimeout(t *testing.T) {
	publisher := &fakePublisher{slow: true}
	events := app.NewEvents(publisher, kerneltest.NewClock(time.Now()), 50*time.Millisecond, slog.New(slog.DiscardHandler))

	started := time.Now()
	events.WorkerUpdated(context.Background(), "w", "active")
	assert.Less(t, time.Since(started), 2*time.Second)
}

// AC-034-05
func TestAC_034_05_ACancelledRequestStillPublishes(t *testing.T) {
	publisher := &fakePublisher{}
	events := app.NewEvents(publisher, kerneltest.NewClock(time.Now()), time.Second, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	events.WorkerUpdated(ctx, "w", "active")

	assert.Len(t, publisher.messages, 1)
}
