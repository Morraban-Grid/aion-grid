package httpadapter_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

type bucket struct {
	decision domain.Decision
	err      error
	taken    []string
}

func (b *bucket) Take(_ context.Context, key string, _ domain.Limit) (domain.Decision, error) {
	b.taken = append(b.taken, key)
	return b.decision, b.err
}

func clientOf(ctx context.Context) (string, bool) {
	client, ok := ctx.Value(clientKey{}).(string)
	return client, ok
}

type clientKey struct{}

// serve runs one request through the middleware and tells whether the handler was reached.
func serve(t *testing.T, store *bucket, client string, logs *bytes.Buffer) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	middleware := platform.RateLimit(platform.RateLimitSettings{Rate: 5, Burst: 9}, platform.RateLimitDependencies{
		Store: store, ClientOf: clientOf, Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})
	reached := false
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if client != "" {
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), clientKey{}, client))
		}
	}, middleware)
	router.GET("/x", func(c *gin.Context) { reached = true; c.String(http.StatusOK, "ok") })
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/x", nil))
	return recorder, reached
}

// AC-015-01
func TestHeadersOfAnAllowedRequest(t *testing.T) {
	store := &bucket{decision: domain.Decision{Allowed: true, Limit: 9, Remaining: 4, Reset: 2500 * time.Millisecond}}
	var logs bytes.Buffer
	recorder, reached := serve(t, store, "client-a", &logs)

	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "9", recorder.Header().Get("RateLimit-Limit"))
	assert.Equal(t, "4", recorder.Header().Get("RateLimit-Remaining"))
	assert.Equal(t, "3", recorder.Header().Get("RateLimit-Reset"), "rounded up to whole seconds")
	assert.Empty(t, recorder.Header().Get("Retry-After"))
	assert.Equal(t, []string{"aion:ratelimit:client-a"}, store.taken)
}

// AC-015-02
func TestARefusedRequest(t *testing.T) {
	store := &bucket{decision: domain.Decision{Allowed: false, Limit: 9, RetryAfter: 1200 * time.Millisecond, Reset: 4 * time.Second}}
	var logs bytes.Buffer
	recorder, reached := serve(t, store, "client-a", &logs)

	assert.False(t, reached)
	assert.Equal(t, http.StatusTooManyRequests, recorder.Code)
	assert.Equal(t, "application/problem+json", recorder.Header().Get("Content-Type"))
	assert.Equal(t, "2", recorder.Header().Get("Retry-After"))
	assert.Equal(t, "9", recorder.Header().Get("RateLimit-Limit"))
	assert.Equal(t, "0", recorder.Header().Get("RateLimit-Remaining"))
	assert.Equal(t, "4", recorder.Header().Get("RateLimit-Reset"))
	var problem struct {
		Type   string `json:"type"`
		Status int    `json:"status"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &problem))
	assert.Equal(t, "urn:aion:problem:rate_limited", problem.Type)
	assert.Equal(t, http.StatusTooManyRequests, problem.Status)
	assert.Contains(t, logs.String(), "rate limited")
	assert.Contains(t, logs.String(), `"client_id":"client-a"`)
}

func TestRetryAfterIsAtLeastOneSecond(t *testing.T) {
	store := &bucket{decision: domain.Decision{Allowed: false, Limit: 9, RetryAfter: time.Millisecond}}
	recorder, _ := serve(t, store, "client-a", &bytes.Buffer{})
	assert.Equal(t, "1", recorder.Header().Get("Retry-After"))
}

// AC-015-06
func TestStoreDownLetsTheRequestPass(t *testing.T) {
	store := &bucket{err: errors.New("connection refused")}
	var logs bytes.Buffer
	recorder, reached := serve(t, store, "client-a", &logs)

	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, recorder.Code)
	for _, name := range []string{"RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset", "Retry-After"} {
		assert.Empty(t, recorder.Header().Get(name), name)
	}
	assert.Contains(t, logs.String(), "rate limiter unavailable")
}

// AC-015-07: a request without a client (refused before by the identity module) uses no token.
func TestRequestWithoutAClientIsNotCounted(t *testing.T) {
	store := &bucket{decision: domain.Decision{Allowed: false}}
	recorder, reached := serve(t, store, "", &bytes.Buffer{})

	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Empty(t, store.taken)
}
