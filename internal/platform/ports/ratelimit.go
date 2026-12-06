package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

// RateLimiter keeps the token buckets of the clients.
type RateLimiter interface {
	// Take removes one token from the bucket of key, and says whether there was one. An error
	// means that the buckets cannot be used right now.
	Take(ctx context.Context, key string, limit domain.Limit) (domain.Decision, error)
}
