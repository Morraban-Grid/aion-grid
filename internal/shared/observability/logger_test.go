package observability_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/shared/observability"
)

func lines(t *testing.T, buffer *bytes.Buffer) []map[string]any {
	t.Helper()
	var result []map[string]any
	for line := range strings.Lines(buffer.String()) {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		result = append(result, entry)
	}
	return result
}

// AC-006-04
func TestAC_006_04_JSONFields(t *testing.T) {
	var buffer bytes.Buffer
	logger := observability.NewLogger(&buffer, "aion", "api", slog.LevelWarn)
	logger.Info("hidden")
	logger.Warn("shown")

	got := lines(t, &buffer)
	require.Len(t, got, 1)
	for _, field := range []string{"time", "level", "msg", "service", "role"} {
		assert.Contains(t, got[0], field)
	}
	assert.Equal(t, "WARN", got[0]["level"])
	assert.Equal(t, "shown", got[0]["msg"])
	assert.Equal(t, "aion", got[0]["service"])
	assert.Equal(t, "api", got[0]["role"])
}

// AC-006-05
func TestAC_006_05_ContextFields(t *testing.T) {
	var buffer bytes.Buffer
	logger := observability.NewLogger(&buffer, "aion", "worker", slog.LevelInfo)
	ctx := kernel.WithTraceID(context.Background(), "trace-1")
	ctx = kernel.WithSpanID(ctx, "span-1")
	ctx = kernel.WithTaskID(ctx, "task-1")
	ctx = kernel.WithWorkerID(ctx, "worker-1")

	logger.InfoContext(ctx, "all")
	logger.InfoContext(context.Background(), "none")
	logger.With("a", 1).WithGroup("g").With("b", 2).InfoContext(ctx, "grouped", "c", 3)

	got := lines(t, &buffer)
	require.Len(t, got, 3)
	want := map[string]string{"trace_id": "trace-1", "span_id": "span-1", "task_id": "task-1", "worker_id": "worker-1"}
	for field, value := range want {
		assert.Equal(t, value, got[0][field])
		assert.NotContains(t, got[1], field)
		assert.Equal(t, value, got[2][field], "top level even with a group")
	}
	assert.EqualValues(t, 1, got[2]["a"])
	assert.Equal(t, map[string]any{"b": 2.0, "c": 3.0}, got[2]["g"])
}
