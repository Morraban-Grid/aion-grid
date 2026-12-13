package httpadapter_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
)

// memory is a store that keeps what it is given.
type memory struct {
	tasks []tasks.Snapshot
	keys  map[string]tasks.KeyRecord
}

func (m *memory) Insert(_ context.Context, task tasks.Snapshot) error {
	m.tasks = append(m.tasks, task)
	return nil
}

func (m *memory) FindKey(_ context.Context, _, key string, _ time.Time) (tasks.ExistingKey, bool, error) {
	record, found := m.keys[key]
	return tasks.ExistingKey{BodyHash: record.BodyHash, TaskID: record.TaskID, Status: "pending"}, found, nil
}

func (m *memory) UpdateStatus(context.Context, tasks.Snapshot) error { return nil }

func (m *memory) ClaimKey(_ context.Context, record tasks.KeyRecord, _ time.Time) (bool, error) {
	m.keys[record.Key] = record
	return true, nil
}

func (m *memory) Add(context.Context, tasks.OutboxEvent) error { return nil }

func (m *memory) Record(context.Context, audit.Entry) error { return nil }

func (m *memory) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

const maxPayload = 1024

// asClient does what the authentication of the identity module does for a valid token.
func asClient(c *gin.Context) {
	principal := identity.Principal{ClientID: "unit-client", Scopes: []string{identity.ScopeTasksRead, identity.ScopeTasksWrite}}
	c.Request = c.Request.WithContext(identity.WithPrincipal(c.Request.Context(), principal))
}

func newAPI(t *testing.T) (http.Handler, *memory) {
	t.Helper()
	store := &memory{keys: map[string]tasks.KeyRecord{}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	module, err := tasks.New(
		tasks.Settings{
			DefaultTimeout: 5 * time.Minute, DefaultMaxRetries: 5,
			MaxPayload: maxPayload, IdempotencyTTL: 24 * time.Hour,
		},
		tasks.Dependencies{
			Tasks: store, Outbox: store, Transactor: store, Audit: store,
			Clock: kernel.SystemClock{}, IDs: kernel.UUIDv7Generator{}, Logger: logger,
		})
	require.NoError(t, err)
	router := api.NewRouter(logger, kernel.UUIDv7Generator{})
	api.Register(router, serve(module), asClient, module.Middleware())
	return router, store
}

type answer struct {
	status int
	id     string
	state  string
	kind   string
	fields []string
}

func post(t *testing.T, handler http.Handler, body string, headers ...string) answer {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Content-Type" {
			request.Header.Del(headers[i])
		}
		request.Header.Add(headers[i], headers[i+1])
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	var decoded struct {
		ID     string `json:"id"`
		Status any    `json:"status"`
		Type   string `json:"type"`
		Errors []struct {
			Field string `json:"field"`
		} `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &decoded), recorder.Body.String())
	assert.NotContains(t, recorder.Body.String(), "s3cr3t-value")
	result := answer{status: recorder.Code, id: decoded.ID, kind: strings.TrimPrefix(decoded.Type, "urn:aion:problem:")}
	result.state, _ = decoded.Status.(string)
	for _, field := range decoded.Errors {
		result.fields = append(result.fields, field.Field)
	}
	return result
}

const valid = `{"type":"chaos.run","payload":{"sleep_ms":1}}`

func TestSubmitAccepted(t *testing.T) {
	handler, store := newAPI(t)
	got := post(t, handler, `{"type":"chaos.run","payload":{"sleep_ms":1},"priority":"high",
		"process_at":"2027-01-02T03:04:05-05:00","timeout_seconds":60,"max_retries":0}`,
		"Content-Type", "application/json; charset=utf-8")
	assert.Equal(t, http.StatusAccepted, got.status)
	assert.Equal(t, "pending", got.state)
	require.Len(t, store.tasks, 1)
	task := store.tasks[0]
	assert.Equal(t, got.id, task.ID.String())
	assert.Equal(t, "unit-client", task.ClientID)
	assert.EqualValues(t, "high", task.Priority)
	assert.Equal(t, time.Date(2027, 1, 2, 8, 4, 5, 0, time.UTC), *task.ProcessAt)
	assert.Equal(t, time.Minute, task.Timeout)
	assert.Equal(t, 0, task.MaxRetries)
	assert.JSONEq(t, `{"sleep_ms":1}`, string(task.Payload))
}

// AC-012-04
func TestAC_012_04_UnreadableBody(t *testing.T) {
	handler, store := newAPI(t)
	for _, body := range []string{``, `{`, `[]`, `"s3cr3t-value"`, `null`, `1`, valid + `{}`, "{\"type\":\"\xff\"}"} {
		got := post(t, handler, body)
		assert.Equal(t, http.StatusBadRequest, got.status, body)
		assert.Equal(t, "bad_request", got.kind, body)
	}
	for _, contentType := range []string{"", "text/plain", "application/xml"} {
		got := post(t, handler, valid, "Content-Type", contentType)
		assert.Equal(t, http.StatusBadRequest, got.status, contentType)
	}
	for body, want := range map[string][]string{
		`{}`: {"payload", "type"},
		`{"type":"chaos.run","payload":{},"priorty":"high"}`:            {"priorty"},
		`{"type":5,"payload":[]}`:                                       {"payload", "type"},
		`{"type":null,"payload":null}`:                                  {"payload", "type"},
		`{"type":"chaos.run","payload":{},"priority":1}`:                {"priority"},
		`{"type":"chaos.run","payload":{},"priority":null}`:             {"priority"},
		`{"type":"chaos.run","payload":{},"process_at":"s3cr3t-value"}`: {"process_at"},
		`{"type":"chaos.run","payload":{},"timeout_seconds":1.5}`:       {"timeout_seconds"},
		`{"type":"chaos.run","payload":{},"timeout_seconds":"5"}`:       {"timeout_seconds"},
		`{"type":"chaos.run","payload":{},"max_retries":true}`:          {"max_retries"},
		// Values the type does not allow, however large.
		`{"type":"chaos.run","payload":{},"timeout_seconds":99999999999999999999}`: {"timeout_seconds"},
		`{"type":"chaos.run","payload":{},"timeout_seconds":10000000000}`:          {"timeout_seconds"},
		`{"type":"chaos.run","payload":{},"max_retries":99999999999999999999}`:     {"max_retries"},
		`{"type":"chaos.run","payload":{},"priority":"s3cr3t-value"}`:              {"priority"},
		`{"type":"s3cr3t-value","payload":{}}`:                                     {"type"},
	} {
		got := post(t, handler, body)
		assert.Equal(t, http.StatusUnprocessableEntity, got.status, body)
		assert.ElementsMatch(t, want, got.fields, body)
	}
	assert.Empty(t, store.tasks)
}

// AC-012-05
func TestAC_012_05_TooLarge(t *testing.T) {
	handler, store := newAPI(t)
	for name, body := range map[string]string{
		"payload": `{"type":"chaos.run","payload":{"a":"` + strings.Repeat("a", maxPayload) + `"}}`,
		"body":    valid + strings.Repeat(" ", maxPayload+16*1024),
	} {
		got := post(t, handler, body)
		assert.Equal(t, http.StatusRequestEntityTooLarge, got.status, name)
		assert.Equal(t, "content_too_large", got.kind, name)
	}
	assert.Empty(t, store.tasks)

	// The largest payload that is allowed reaches the schema.
	largest := `{"a":"` + strings.Repeat("a", maxPayload-8) + `"}`
	require.Len(t, largest, maxPayload)
	got := post(t, handler, `{"type":"chaos.run","payload":`+largest+`}`)
	assert.Equal(t, []string{"payload.a"}, got.fields)
}

// AC-012-06, AC-012-07, ADR-0089: bodies are compared as JSON values.
func TestSubmitSameData(t *testing.T) {
	handler, store := newAPI(t)
	first := post(t, handler, `{"type":"chaos.run","payload":{"sleep_ms":1,"panic":false}}`, "Idempotency-Key", "k")
	require.Equal(t, http.StatusAccepted, first.status)

	again := post(t, handler, "{ \"payload\": {\"panic\": false, \"sleep_ms\": 1},\n \"type\": \"chaos.run\" }",
		"Idempotency-Key", "k")
	assert.Equal(t, http.StatusOK, again.status)
	assert.Equal(t, first.id, again.id)

	for _, body := range []string{
		`{"type":"chaos.run","payload":{"sleep_ms":1.0,"panic":false}}`,
		`{"type":"chaos.run","payload":{"sleep_ms":1,"panic":false},"priority":"default"}`,
	} {
		got := post(t, handler, body, "Idempotency-Key", "k")
		assert.Equal(t, http.StatusConflict, got.status, body)
	}
	assert.Len(t, store.tasks, 1)
}

// AC-012-10
func TestAC_012_10_BadKey(t *testing.T) {
	handler, store := newAPI(t)
	for _, key := range []string{"", strings.Repeat("k", 256), "a b", "a\tb", "clé"} {
		got := post(t, handler, valid, "Idempotency-Key", key)
		assert.Equal(t, http.StatusUnprocessableEntity, got.status, key)
		assert.Equal(t, []string{"Idempotency-Key"}, got.fields, key)
	}
	twice := post(t, handler, valid, "Idempotency-Key", "a", "Idempotency-Key", "b")
	assert.Equal(t, []string{"Idempotency-Key"}, twice.fields)
	assert.Empty(t, store.tasks)

	for _, key := range []string{"k", strings.Repeat("k", 255), "!~"} {
		assert.Equal(t, http.StatusAccepted, post(t, handler, valid, "Idempotency-Key", key).status, key)
	}
}

// AC-014-01: without the principal of the authentication, nothing is submitted.
func TestSubmissionNeedsAClient(t *testing.T) {
	store := &memory{keys: map[string]tasks.KeyRecord{}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	module, err := tasks.New(
		tasks.Settings{DefaultTimeout: time.Minute, DefaultMaxRetries: 1, MaxPayload: maxPayload, IdempotencyTTL: time.Hour},
		tasks.Dependencies{Tasks: store, Outbox: store, Transactor: store, Audit: store,
			Clock: kernel.SystemClock{}, IDs: kernel.UUIDv7Generator{}, Logger: logger})
	require.NoError(t, err)
	router := api.NewRouter(logger, kernel.UUIDv7Generator{})
	api.Register(router, serve(module), module.Middleware())

	got := post(t, router, `{"type":"chaos.run","payload":{}}`)
	assert.Equal(t, http.StatusUnauthorized, got.status)
	assert.Equal(t, "unauthenticated", got.kind)
	assert.Empty(t, store.tasks)
}

// AC-014-10: every route of the module has its scope.
func TestScopesOfTheRoutes(t *testing.T) {
	got := map[string]string{}
	for _, requirement := range tasks.Scopes() {
		got[requirement.Method+" "+requirement.Path] = requirement.Scope
	}
	assert.Equal(t, map[string]string{
		"POST /api/v1/tasks":               "tasks:write",
		"GET /api/v1/tasks":                "tasks:read",
		"GET /api/v1/tasks/:id":            "tasks:read",
		"GET /api/v1/tasks/:id/executions": "tasks:read",
		"POST /api/v1/tasks/:id/cancel":    "tasks:write",
		"GET /api/v1/task-types":           "tasks:read",
		"GET /api/v1/dlq":                  "dlq:read",
		"POST /api/v1/dlq/retry":           "dlq:write",
		"POST /api/v1/dlq/discard":         "dlq:write",
	}, got)
}
