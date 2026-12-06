package httpadapter_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
)

var created = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

type fakeReader struct {
	task    tasks.Snapshot
	summary tasks.Summary
	filter  tasks.TaskFilter
}

func (f *fakeReader) Get(_ context.Context, id kernel.ID) (tasks.Snapshot, bool, error) {
	return f.task, id == f.task.ID, nil
}

func (f *fakeReader) Exists(_ context.Context, id kernel.ID) (bool, error) {
	return id == f.task.ID, nil
}

func (f *fakeReader) List(_ context.Context, filter tasks.TaskFilter) ([]tasks.Summary, error) {
	f.filter = filter
	return []tasks.Summary{f.summary}, nil
}

type fakeExecutions struct{ list []execution.Execution }

func (f fakeExecutions) ListByTask(context.Context, kernel.ID) ([]execution.Execution, error) {
	return f.list, nil
}

func queryAPI(t *testing.T, reader *fakeReader, executions fakeExecutions) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	module, err := tasks.New(
		tasks.Settings{DefaultTimeout: time.Minute, DefaultMaxRetries: 1, MaxPayload: 1024, IdempotencyTTL: time.Hour},
		tasks.Dependencies{Reader: reader, Executions: executions, Clock: kernel.SystemClock{}, IDs: kernel.UUIDv7Generator{}, Logger: logger})
	require.NoError(t, err)
	router := api.NewRouter(logger, kernel.UUIDv7Generator{})
	api.Register(router, module.HTTP(), asClient, module.Middleware())
	return router
}

func get(handler http.Handler, path string) (int, string) {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder.Code, recorder.Body.String()
}

func fixture() *fakeReader {
	id := uuid.NewV7()
	finished := created.Add(time.Minute)
	return &fakeReader{
		task: tasks.Snapshot{
			ID: id, Type: "chaos.run", ClientID: "anonymous", Priority: "high", Status: "succeeded",
			Payload: []byte(`{"sleep_ms":1}`), Timeout: time.Minute, MaxRetries: 2, AttemptCount: 1,
			Result: []byte(`{"ok":true}`), ResultRefs: []string{"s3://aion-files/a"}, LastError: "boom",
			IdempotencyKey: "s3cr3t-key", CreatedAt: created, UpdatedAt: finished, FinishedAt: &finished,
		},
		summary: tasks.Summary{
			ID: id, Type: "chaos.run", Status: "queued", Priority: "low", AttemptCount: 2,
			CreatedAt: created, UpdatedAt: created,
		},
	}
}

// AC-013-01
func TestAC_013_01_GetTask(t *testing.T) {
	reader := fixture()
	status, body := get(queryAPI(t, reader, fakeExecutions{}), "/api/v1/tasks/"+reader.task.ID.String())
	assert.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{
	  "id": "`+reader.task.ID.String()+`", "type": "chaos.run", "status": "succeeded", "priority": "high",
	  "payload": {"sleep_ms": 1}, "process_at": null, "timeout_seconds": 60, "max_retries": 2,
	  "attempt_count": 1, "result": {"ok": true}, "result_refs": ["s3://aion-files/a"], "last_error": "boom",
	  "client_id": "anonymous", "trace_id": null, "created_at": "2026-12-05T12:00:00Z",
	  "updated_at": "2026-12-05T12:01:00Z", "finished_at": "2026-12-05T12:01:00Z"
	}`, body)
	assert.NotContains(t, body, "s3cr3t-key")

	// A task that has not started shows nulls.
	reader.task = tasks.Snapshot{
		ID: reader.task.ID, Type: "chaos.run", ClientID: "anonymous", Priority: "default", Status: "pending",
		Payload: []byte(`{}`), Timeout: time.Minute, CreatedAt: created, UpdatedAt: created,
	}
	_, body = get(queryAPI(t, reader, fakeExecutions{}), "/api/v1/tasks/"+reader.task.ID.String())
	assert.JSONEq(t, `{
	  "id": "`+reader.task.ID.String()+`", "type": "chaos.run", "status": "pending", "priority": "default",
	  "payload": {}, "process_at": null, "timeout_seconds": 60, "max_retries": 0, "attempt_count": 0,
	  "result": null, "result_refs": null, "last_error": null, "client_id": "anonymous", "trace_id": null,
	  "created_at": "2026-12-05T12:00:00Z", "updated_at": "2026-12-05T12:00:00Z", "finished_at": null
	}`, body)
}

// AC-013-02
func TestAC_013_02_NotATask(t *testing.T) {
	handler := queryAPI(t, fixture(), fakeExecutions{})
	for _, id := range []string{uuid.NewV7().String(), "1", "not-a-uuid", "00000000-0000-0000-0000-00000000000g", "%2e%2e", "secret"} {
		for _, suffix := range []string{"", "/executions"} {
			status, body := get(handler, "/api/v1/tasks/"+id+suffix)
			assert.Equal(t, http.StatusNotFound, status, id+suffix)
			assert.Contains(t, body, "urn:aion:problem:not_found")
		}
	}
}

// AC-013-03
func TestListItem(t *testing.T) {
	reader := fixture()
	status, body := get(queryAPI(t, reader, fakeExecutions{}), "/api/v1/tasks?status=queued&type=chaos.run&limit=10")
	assert.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"items": [{
	  "id": "`+reader.summary.ID.String()+`", "type": "chaos.run", "status": "queued", "priority": "low",
	  "attempt_count": 2, "last_error": null, "process_at": null, "created_at": "2026-12-05T12:00:00Z",
	  "updated_at": "2026-12-05T12:00:00Z", "finished_at": null}], "next_cursor": null}`, body)
	assert.Equal(t, 11, reader.filter.Limit)
	assert.Equal(t, "chaos.run", *reader.filter.Type)
}

// AC-013-06: the time filters are read by the application, so a bad one is 422 and not 400.
func TestInvalidTimeFilterIs422(t *testing.T) {
	status, body := get(queryAPI(t, fixture(), fakeExecutions{}), "/api/v1/tasks?created_from=yesterday&status=done")
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Contains(t, body, `"created_from"`)
	assert.Contains(t, body, `"status"`)
}

// AC-013-08
func TestAC_013_08_ExecutionsShape(t *testing.T) {
	reader := fixture()
	worker := uuid.NewV7()
	finished := created.Add(time.Second)
	executions := fakeExecutions{list: []execution.Execution{
		{ID: uuid.NewV7(), TaskID: reader.task.ID, AttemptNumber: 1, WorkerID: worker, StartedAt: created,
			FinishedAt: &finished, Outcome: "retryable_error", Error: "boom"},
		{ID: uuid.NewV7(), TaskID: reader.task.ID, AttemptNumber: 2, WorkerID: worker, StartedAt: finished},
	}}
	status, body := get(queryAPI(t, reader, executions), "/api/v1/tasks/"+reader.task.ID.String()+"/executions")
	assert.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"items": [
	  {"id": "`+executions.list[0].ID.String()+`", "attempt_number": 1, "worker_id": "`+worker.String()+`",
	   "started_at": "2026-12-05T12:00:00Z", "finished_at": "2026-12-05T12:00:01Z",
	   "outcome": "retryable_error", "error": "boom"},
	  {"id": "`+executions.list[1].ID.String()+`", "attempt_number": 2, "worker_id": "`+worker.String()+`",
	   "started_at": "2026-12-05T12:00:01Z", "finished_at": null, "outcome": null, "error": null}
	], "next_cursor": null}`, body)

	_, body = get(queryAPI(t, reader, fakeExecutions{}), "/api/v1/tasks/"+reader.task.ID.String()+"/executions")
	assert.JSONEq(t, `{"items": [], "next_cursor": null}`, body)
}
