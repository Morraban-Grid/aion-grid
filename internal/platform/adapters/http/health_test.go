package httpadapter_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Morraban-Grid/aion-grid/internal/platform"
)

type checker struct {
	name string
	err  error
}

func (c checker) Name() string                { return c.name }
func (c checker) Check(context.Context) error { return c.err }

func get(module *platform.Module, path string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	module.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}

func module(redisErr error) *platform.Module {
	return platform.New(slog.New(slog.DiscardHandler), checker{name: "postgres"}, checker{"redis", redisErr})
}

// AC-007-03
func TestAC_007_03_Liveness(t *testing.T) {
	response := get(module(errors.New("down")), "/healthz")
	assert.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"status":"ok"}`, response.Body.String())
}

// AC-007-05
func TestAC_007_05_NotReady(t *testing.T) {
	response := get(module(errors.New("password=hunter2 host=10.0.0.1")), "/readyz")
	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	// The body never carries the cause.
	assert.JSONEq(t, `{"status":"unavailable","checks":{"postgres":"ok","redis":"unreachable"}}`, response.Body.String())

	healthy := module(nil)
	assert.Equal(t, http.StatusOK, get(healthy, "/readyz").Code)
	healthy.Stopping()
	assert.Equal(t, http.StatusServiceUnavailable, get(healthy, "/readyz").Code)
}
