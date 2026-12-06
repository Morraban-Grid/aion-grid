package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
)

// TokenVerifier checks an access token. It returns an error of kind unauthenticated when the
// token is not good, and of kind unavailable when the keys to check it cannot be had.
type TokenVerifier interface {
	Verify(ctx context.Context, token string) (domain.Principal, error)
}
