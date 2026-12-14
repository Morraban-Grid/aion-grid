package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution/app"
	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

// store holds how many rows of each kind are left and what the calls asked.
type store struct {
	left    map[string]int
	calls   []string
	cutoffs map[string]time.Time
	failOn  string
	onCall  func(kind string)
}

func (s *store) take(kind string, at time.Time, limit int) (int, error) {
	s.calls = append(s.calls, kind)
	s.cutoffs[kind] = at
	if s.onCall != nil {
		s.onCall(kind)
	}
	if s.failOn == kind {
		return 0, assert.AnError
	}
	n := min(s.left[kind], limit)
	s.left[kind] -= n
	return n, nil
}

func (s *store) DeleteEndedTasks(_ context.Context, at time.Time, limit int) (int, error) {
	return s.take("tasks", at, limit)
}
func (s *store) DeleteAuditEntries(_ context.Context, at time.Time, limit int) (int, error) {
	return s.take("audit", at, limit)
}
func (s *store) DeletePublishedEvents(_ context.Context, at time.Time, limit int) (int, error) {
	return s.take("outbox", at, limit)
}
func (s *store) DeleteExpiredKeys(_ context.Context, at time.Time, limit int) (int, error) {
	return s.take("keys", at, limit)
}

func newStore(tasks, audit, outbox, keys int) *store {
	return &store{left: map[string]int{"tasks": tasks, "audit": audit, "outbox": outbox, "keys": keys}, cutoffs: map[string]time.Time{}}
}

var now = time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)

func handler(s *store, days int, out io.Writer) app.Retention {
	return app.Retention{Store: s, Days: days, Clock: fixedClock{now}, Logger: slog.New(slog.NewJSONHandler(out, nil)), Batch: 10}
}

func TestAC_032_09_10_11_DeletesInBatchesUntilNothingIsLeft(t *testing.T) {
	s := newStore(25, 10, 3, 0)
	var logs bytes.Buffer
	result, err := handler(s, 30, &logs).Handle(t.Context(), domain.Input{Payload: []byte(`{}`)})
	require.NoError(t, err)
	assert.JSONEq(t, `{"tasks":25,"audit_entries":10,"outbox_events":3,"idempotency_keys":0}`, string(result.JSON))
	assert.Equal(t, []string{"tasks", "tasks", "tasks", "audit", "audit", "outbox", "keys"}, s.calls)
	assert.Equal(t, now.AddDate(0, 0, -30), s.cutoffs["tasks"])
	assert.Equal(t, now.AddDate(0, 0, -30), s.cutoffs["audit"])
	assert.Equal(t, now.AddDate(0, 0, -30), s.cutoffs["outbox"])
	assert.Equal(t, now, s.cutoffs["keys"], "a key is deleted when it has expired, whatever its age")

	// AC-032-12: the log has the numbers and nothing else.
	var line map[string]any
	require.NoError(t, json.Unmarshal(logs.Bytes(), &line))
	assert.Equal(t, "retention done", line["msg"])
	assert.EqualValues(t, 25, line["tasks"])
	assert.EqualValues(t, 10, line["audit_entries"])

	again, err := handler(s, 30, io.Discard).Handle(t.Context(), domain.Input{Payload: []byte(`{}`)})
	require.NoError(t, err)
	assert.JSONEq(t, `{"tasks":0,"audit_entries":0,"outbox_events":0,"idempotency_keys":0}`, string(again.JSON))
}

func TestAC_032_14_TheDaysAreTheOnesOfTheHandler(t *testing.T) {
	s := newStore(0, 0, 0, 0)
	_, err := handler(s, 7, io.Discard).Handle(t.Context(), domain.Input{Payload: []byte(`{}`)})
	require.NoError(t, err)
	assert.Equal(t, now.AddDate(0, 0, -7), s.cutoffs["tasks"])
}

func TestAC_032_06_OnlyAnEmptyPayload(t *testing.T) {
	for _, payload := range []string{`{"days":1}`, `[]`, `nope`, ``} {
		s := newStore(5, 5, 5, 5)
		_, err := handler(s, 30, io.Discard).Handle(t.Context(), domain.Input{Payload: []byte(payload)})
		require.Error(t, err, payload)
		assert.True(t, domain.IsPermanent(err), payload)
		assert.Empty(t, s.calls, "nothing is deleted")
	}
}

func TestAC_032_13_StopsBetweenBatches(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s := newStore(100, 100, 0, 0)
	s.onCall = func(string) { cancel() }
	_, err := handler(s, 30, io.Discard).Handle(ctx, domain.Input{Payload: []byte(`{}`)})
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, []string{"tasks"}, s.calls, "one batch was done and the next one did not start")
	assert.Equal(t, 90, s.left["tasks"])
}

func TestAC_032_13_ADatabaseErrorFailsTheTask(t *testing.T) {
	s := newStore(5, 5, 5, 5)
	s.failOn = "audit"
	_, err := handler(s, 30, io.Discard).Handle(t.Context(), domain.Input{Payload: []byte(`{}`)})
	require.ErrorIs(t, err, assert.AnError)
	assert.False(t, domain.IsPermanent(err), "it is retried like any task")
}
