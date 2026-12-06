package httpadapter_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
)

// AC-011-01
func TestAC_011_01_ListTaskTypes(t *testing.T) {
	module, err := tasks.New(tasks.Settings{DefaultTimeout: 300_000_000_000, DefaultMaxRetries: 5})
	require.NoError(t, err)
	router := api.NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), kernel.UUIDv7Generator{})
	api.Register(router, module.HTTP())

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/task-types", nil))

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
	assert.NotEmpty(t, recorder.Header().Get("X-Request-ID"))
	assert.JSONEq(t, `{
	  "items": [{
	    "name": "chaos.run",
	    "runtime": "go",
	    "default_priority": "default",
	    "default_timeout_seconds": 300,
	    "max_timeout_seconds": 3600,
	    "default_max_retries": 5,
	    "schema": {
	      "$schema": "https://json-schema.org/draft/2020-12/schema",
	      "type": "object",
	      "additionalProperties": false,
	      "properties": {
	        "sleep_ms": {"type": "integer", "minimum": 0, "maximum": 3600000, "default": 0},
	        "fail_times": {"type": "integer", "minimum": 0, "maximum": 100, "default": 0},
	        "fail_permanently": {"type": "boolean", "default": false},
	        "panic": {"type": "boolean", "default": false},
	        "ignore_cancellation": {"type": "boolean", "default": false}
	      }
	    }
	  }],
	  "next_cursor": null
	}`, recorder.Body.String())
}
