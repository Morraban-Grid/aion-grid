package domain_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

var at = time.Date(2026, 12, 14, 10, 30, 0, 123, time.FixedZone("x", 3600))

func decode(t *testing.T, event domain.Event) map[string]any {
	t.Helper()
	raw, err := event.Encode()
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

// AC-034-01
func TestAC_034_01_TheEventIsJSONWithTypeTimeAndData(t *testing.T) {
	out := decode(t, domain.TaskStatusChanged(at, "t-1", "queued", "running"))
	assert.Equal(t, "task.status_changed", out["type"])
	assert.Equal(t, "2026-12-14T09:30:00.000000123Z", out["at"], "the time is UTC and RFC 3339")
	assert.Equal(t, map[string]any{"task_id": "t-1", "from": "queued", "to": "running"}, out["data"])
	assert.Len(t, out, 3)

	kind, ok := domain.TypeOf([]byte(`{"type":"worker.updated","at":"x","data":{}}`))
	assert.True(t, ok)
	assert.Equal(t, domain.EventWorkerUpdated, kind)
	_, ok = domain.TypeOf([]byte(`not json`))
	assert.False(t, ok)
	_, ok = domain.TypeOf([]byte(`{"data":{}}`))
	assert.False(t, ok)
}

// AC-034-02
func TestAC_034_02_ANewTaskHasAnEmptyFrom(t *testing.T) {
	out := decode(t, domain.TaskStatusChanged(at, "t-1", "", "pending"))
	assert.Equal(t, "", out["data"].(map[string]any)["from"])
}

// AC-034-03
func TestAC_034_03_TheWorkerEvent(t *testing.T) {
	out := decode(t, domain.WorkerUpdated(at, "w-1", "lost"))
	assert.Equal(t, "worker.updated", out["type"])
	assert.Equal(t, map[string]any{"worker_id": "w-1", "status": "lost"}, out["data"])
}

// AC-034-04
func TestAC_034_04_TheQueueEventCarriesTheFieldsItIsGiven(t *testing.T) {
	out := decode(t, domain.QueueStats(at, map[string]any{"name": "go.default", "paused": true}))
	assert.Equal(t, "queue.stats", out["type"])
	assert.Equal(t, map[string]any{"name": "go.default", "paused": true}, out["data"])
}

// AC-034-13
func TestAC_034_13_TheResetHasNoData(t *testing.T) {
	out := decode(t, domain.StreamReset(at))
	assert.Equal(t, "stream.reset", out["type"])
	assert.Equal(t, map[string]any{}, out["data"])
}
