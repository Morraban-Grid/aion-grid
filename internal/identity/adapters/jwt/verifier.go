// Package jwtadapter verifies the JWT access tokens of Ory Hydra.
package jwtadapter

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// skew is the difference between clocks that is forgiven for exp and nbf.
const skew = 30 * time.Second

// Config holds what a Verifier needs.
type Config struct {
	Issuer   string
	Audience string
	JWKSURL  string
	Client   *http.Client // optional
	Clock    kernel.Clock
}

// Verifier implements ports.TokenVerifier with the keys of a JWKS endpoint.
type Verifier struct {
	parser *jwt.Parser
	keys   *keySet
}

// New returns a verifier. Nothing is read from the network until the first token arrives.
func New(config Config) *Verifier {
	client := config.Client
	if client == nil {
		client = &http.Client{Timeout: fetchTimeout}
	}
	return &Verifier{
		parser: jwt.NewParser(
			jwt.WithValidMethods([]string{"RS256", "ES256"}),
			jwt.WithIssuer(config.Issuer),
			jwt.WithAudience(config.Audience),
			jwt.WithExpirationRequired(),
			jwt.WithLeeway(skew),
			jwt.WithTimeFunc(config.Clock.Now),
		),
		keys: &keySet{url: config.JWKSURL, client: client, clock: config.Clock},
	}
}

type claims struct {
	jwt.RegisteredClaims
	ClientID string   `json:"client_id"`
	Scope    string   `json:"scope"`
	Scp      []string `json:"scp"`
	Role     string   `json:"role"`
}

// Verify checks the signature, the issuer, the audience and the times of a token.
func (v *Verifier) Verify(ctx context.Context, raw string) (domain.Principal, error) {
	var content claims
	_, err := v.parser.ParseWithClaims(raw, &content, func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		if kid == "" {
			return nil, domain.ReasonKey
		}
		key, err := v.keys.key(ctx, kid)
		if err != nil {
			return nil, err
		}
		// The key has to fit the algorithm; the library checks the rest.
		switch key.(type) {
		case *rsa.PublicKey:
			if token.Method.Alg() != "RS256" {
				return nil, domain.ReasonSignature
			}
		case *ecdsa.PublicKey:
			if token.Method.Alg() != "ES256" {
				return nil, domain.ReasonSignature
			}
		}
		return key, nil
	})
	if err != nil {
		return domain.Principal{}, refusal(err)
	}
	if content.ClientID == "" {
		return domain.Principal{}, refused(domain.ReasonClaims)
	}
	scopes := append(strings.Fields(content.Scope), content.Scp...)
	seen := make(map[string]bool, len(scopes))
	unique := scopes[:0]
	for _, scope := range scopes {
		if scope != "" && !seen[scope] {
			seen[scope] = true
			unique = append(unique, scope)
		}
	}
	principal := domain.Principal{
		ClientID: content.ClientID, Scopes: unique, Subject: content.Subject, Role: domain.Role(content.Role),
	}
	// A user is the client of its requests, not the dashboard: the audit log, the idempotency keys
	// and the rate limit are of the person (ADR-0138).
	if principal.Role.Valid() && principal.Subject != "" {
		principal.ClientID = principal.Subject
	}
	return principal, nil
}

func refused(reason domain.Reason) error {
	return kernel.WrapError(kernel.KindUnauthenticated, "The access token is missing or not valid.", reason)
}

// refusal turns the error of the library into an error of the application. The message is the
// same for every reason: the client is not told which check failed.
func refusal(err error) error {
	var unavailable *kernel.Error
	if errors.As(err, &unavailable) && unavailable.Kind == kernel.KindUnavailable {
		return unavailable
	}
	reason := domain.ReasonMalformed
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		reason = domain.ReasonExpired
	case errors.Is(err, jwt.ErrTokenNotValidYet):
		reason = domain.ReasonNotYetValid
	case errors.Is(err, jwt.ErrTokenInvalidIssuer):
		reason = domain.ReasonIssuer
	case errors.Is(err, jwt.ErrTokenInvalidAudience):
		reason = domain.ReasonAudience
	case errors.Is(err, jwt.ErrTokenSignatureInvalid), errors.Is(err, domain.ReasonSignature):
		reason = domain.ReasonSignature
	case errors.Is(err, domain.ReasonKey):
		reason = domain.ReasonKey
	}
	return refused(reason)
}
