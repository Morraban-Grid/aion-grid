package ports

import (
	"context"
	"time"
)

// LoginRequest is a login that Hydra asks Aion to answer. With Skip, Hydra already knows Subject.
type LoginRequest struct {
	Skip    bool
	Subject string
}

// ConsentRequest is a consent that Hydra asks Aion to answer.
type ConsentRequest struct {
	ClientID   string
	ClientName string
	Subject    string
	// Scopes are the ones that the client asked for.
	Scopes []string
}

// Grant is what an accepted consent gives to the access token.
type Grant struct {
	Scopes   []string
	Audience string
	Role     string
}

// DashboardClient is the OAuth2 client of the dashboard.
type DashboardClient struct {
	ID, Name            string
	RedirectURI         string
	PostLogoutURI       string
	Scopes              []string
	Audience            string
	AccessTokenLifespan time.Duration
}

// OAuthProvider is the admin API of Hydra. Each accept or reject answers where the browser goes
// next. An unknown challenge is not found, a used one a conflict, and a Hydra that does not
// answer is unavailable.
type OAuthProvider interface {
	LoginRequest(ctx context.Context, challenge string) (LoginRequest, error)
	AcceptLogin(ctx context.Context, challenge, subject string, remember time.Duration) (string, error)
	RejectLogin(ctx context.Context, challenge string) (string, error)
	ConsentRequest(ctx context.Context, challenge string) (ConsentRequest, error)
	AcceptConsent(ctx context.Context, challenge string, grant Grant) (string, error)
	RejectConsent(ctx context.Context, challenge string) (string, error)
	AcceptLogout(ctx context.Context, challenge string) (string, error)
	// SaveClient creates the client or replaces it.
	SaveClient(ctx context.Context, client DashboardClient) error
}

// LoginLimiter counts the attempts of a login.
type LoginLimiter interface {
	// Allow counts one attempt of the key, or says how long to wait. An error means that the
	// attempts cannot be counted now.
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}
