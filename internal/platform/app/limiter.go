package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
	"github.com/Morraban-Grid/aion-grid/internal/platform/ports"
)

const keyPrefix = "aion:ratelimit:"

// Limiter limits the requests of each client. When the buckets cannot be used it lets the request
// pass (ADR-0097): a failure of Redis does not stop the API.
type Limiter struct {
	store   ports.RateLimiter
	limit   domain.Limit
	timeout time.Duration
	log     *slog.Logger
}

// NewLimiter returns a limiter that waits at most timeout for the store.
func NewLimiter(store ports.RateLimiter, limit domain.Limit, timeout time.Duration, log *slog.Logger) *Limiter {
	return &Limiter{store: store, limit: limit, timeout: timeout, log: log}
}

// Allow takes a token of the client. The second value tells whether the decision is known: it is
// false when the store failed, and then the request is allowed.
func (l *Limiter) Allow(ctx context.Context, client string) (domain.Decision, bool) {
	waiting, cancel := context.WithTimeout(ctx, l.timeout)
	defer cancel()
	decision, err := l.store.Take(waiting, keyPrefix+client, l.limit)
	if err != nil {
		l.log.WarnContext(ctx, "rate limiter unavailable", "error", err.Error())
		return domain.Decision{Allowed: true}, false
	}
	return decision, true
}
