package app_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/platform/app"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

type store struct {
	decision domain.Decision
	err      error
	block    bool
	key      string
	limit    domain.Limit
}

func (s *store) Take(ctx context.Context, key string, limit domain.Limit) (domain.Decision, error) {
	s.key, s.limit = key, limit
	if s.block {
		<-ctx.Done()
		return domain.Decision{}, ctx.Err()
	}
	return s.decision, s.err
}

var limit = domain.Limit{Rate: 5, Burst: 9}

func TestAllowPassesTheDecisionOfTheStore(t *testing.T) {
	want := domain.Decision{Allowed: false, Limit: 9, RetryAfter: time.Second}
	s := &store{decision: want}
	var logs bytes.Buffer
	limiter := app.NewLimiter(s, limit, time.Second, slog.New(slog.NewJSONHandler(&logs, nil)))

	got, known := limiter.Allow(context.Background(), "client-a")

	assert.True(t, known)
	assert.Equal(t, want, got)
	assert.Equal(t, "aion:ratelimit:client-a", s.key)
	assert.Equal(t, limit, s.limit)
	assert.Empty(t, logs.String())
}

// AC-015-06
func TestAllowFailsOpen(t *testing.T) {
	s := &store{err: errors.New("connection refused")}
	var logs bytes.Buffer
	limiter := app.NewLimiter(s, limit, time.Second, slog.New(slog.NewJSONHandler(&logs, nil)))

	got, known := limiter.Allow(context.Background(), "client-a")

	assert.False(t, known)
	assert.True(t, got.Allowed)
	assert.Contains(t, logs.String(), `"level":"WARN"`)
	assert.Contains(t, logs.String(), "rate limiter unavailable")
}

// AC-015-06: a store that does not answer cannot hold the request.
func TestAllowGivesUpWaiting(t *testing.T) {
	limiter := app.NewLimiter(&store{block: true}, limit, 20*time.Millisecond, slog.New(slog.DiscardHandler))

	started := time.Now()
	got, known := limiter.Allow(context.Background(), "client-a")

	assert.Less(t, time.Since(started), time.Second)
	assert.False(t, known)
	assert.True(t, got.Allowed)
}

func TestAllowedRequestsAreNotLogged(t *testing.T) {
	var logs bytes.Buffer
	limiter := app.NewLimiter(&store{decision: domain.Decision{Allowed: true}}, limit, time.Second,
		slog.New(slog.NewJSONHandler(&logs, nil)))
	_, known := limiter.Allow(context.Background(), "client-a")
	require.True(t, known)
	assert.Empty(t, logs.String())
}
