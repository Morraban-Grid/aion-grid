package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	// DashboardClientID is the only client whose consent is accepted (ADR-0138).
	DashboardClientID = "aion-dashboard"
	// rememberFor is how long Hydra remembers a login.
	rememberFor = 8 * time.Hour
	scopeOpenID = "openid"
	// noUserHash is checked when there is no user, so that the answer takes the same time.
	noUserHash = "$argon2id$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

// TooManyAttempts says how long to wait before the next login attempt.
type TooManyAttempts struct{ RetryAfter time.Duration }

func (e *TooManyAttempts) Error() string { return "too many login attempts" }

// Unwrap gives the error that the client sees.
func (e *TooManyAttempts) Unwrap() error {
	return kernel.NewError(kernel.KindRateLimited, "Too many login attempts. Try again later.")
}

// SessionsDependencies are what login, consent and logout need.
type SessionsDependencies struct {
	Repository ports.UserRepository
	Hasher     ports.PasswordHasher
	Provider   ports.OAuthProvider
	Limiter    ports.LoginLimiter
	Audience   string
	Logger     *slog.Logger
}

// Sessions answers the challenges of Hydra (FR-037).
type Sessions struct{ deps SessionsDependencies }

// NewSessions returns the use cases.
func NewSessions(deps SessionsDependencies) *Sessions { return &Sessions{deps: deps} }

// LoginAttempt is what the login screen sends.
type LoginAttempt struct {
	Challenge string
	Email     string
	Password  string
	// Address is where the attempt comes from, to limit attempts.
	Address string
}

// ConsentView is what the consent screen shows.
type ConsentView struct {
	ClientName string
	Scopes     []string
}

func challengeRequired(challenge, field string) error {
	if challenge == "" {
		return kernel.InvalidInput("the request is not valid", kernel.FieldError{Field: field, Message: "is required"})
	}
	return nil
}

// LoginSkips reports whether Hydra already knows the user of the challenge.
func (s *Sessions) LoginSkips(ctx context.Context, challenge string) (bool, error) {
	if err := challengeRequired(challenge, "login_challenge"); err != nil {
		return false, err
	}
	request, err := s.deps.Provider.LoginRequest(ctx, challenge)
	return request.Skip, err
}

// Login answers a login challenge and returns where the browser goes next.
func (s *Sessions) Login(ctx context.Context, attempt LoginAttempt) (string, error) {
	if err := challengeRequired(attempt.Challenge, "login_challenge"); err != nil {
		return "", err
	}
	request, err := s.deps.Provider.LoginRequest(ctx, attempt.Challenge)
	if err != nil {
		return "", err
	}
	if request.Skip {
		user, ok, err := s.activeUser(ctx, request.Subject)
		switch {
		case err != nil:
			return "", err
		case !ok:
			return s.deps.Provider.RejectLogin(ctx, attempt.Challenge)
		}
		return s.deps.Provider.AcceptLogin(ctx, attempt.Challenge, user.ID.String(), rememberFor)
	}
	user, err := s.check(ctx, attempt)
	if err != nil {
		return "", err
	}
	s.deps.Logger.InfoContext(ctx, "logged in", "user_id", user.ID.String())
	return s.deps.Provider.AcceptLogin(ctx, attempt.Challenge, user.ID.String(), rememberFor)
}

// check verifies the email and the password of an attempt. Every failure looks the same.
func (s *Sessions) check(ctx context.Context, attempt LoginAttempt) (domain.User, error) {
	email := strings.TrimSpace(attempt.Email)
	var fields []kernel.FieldError
	if email == "" {
		fields = append(fields, kernel.FieldError{Field: "email", Message: "is required"})
	}
	if attempt.Password == "" {
		fields = append(fields, kernel.FieldError{Field: "password", Message: "is required"})
	}
	if len(fields) > 0 {
		return domain.User{}, kernel.InvalidInput("the request is not valid", fields...)
	}
	// Only a hash of the address and the email is kept.
	key := sha256.Sum256([]byte(attempt.Address + "\x00" + strings.ToLower(email)))
	allowed, retry, err := s.deps.Limiter.Allow(ctx, hex.EncodeToString(key[:]))
	switch {
	case err != nil:
		s.deps.Logger.WarnContext(ctx, "login attempts cannot be counted", "error", err.Error())
	case !allowed:
		s.deps.Logger.InfoContext(ctx, "too many login attempts")
		return domain.User{}, &TooManyAttempts{RetryAfter: retry}
	}

	user, err := s.deps.Repository.ByEmail(ctx, email)
	found := err == nil
	if err != nil && kernel.KindOf(err) != kernel.KindNotFound {
		return domain.User{}, err
	}
	hash := user.PasswordHash
	if !found {
		hash = noUserHash
	}
	right, err := s.deps.Hasher.Verify(ctx, hash, attempt.Password)
	if err != nil {
		return domain.User{}, err
	}
	if !found || !right || !user.Active {
		s.deps.Logger.InfoContext(ctx, "login refused")
		return domain.User{}, kernel.NewError(kernel.KindUnauthenticated, "The email or the password is not right.")
	}
	return user, nil
}

// activeUser returns the user of a subject when there is one and it is active.
func (s *Sessions) activeUser(ctx context.Context, subject string) (domain.User, bool, error) {
	id, err := uuid.Parse(subject)
	if err != nil {
		return domain.User{}, false, nil
	}
	user, err := s.deps.Repository.ByID(ctx, id)
	switch {
	case kernel.KindOf(err) == kernel.KindNotFound:
		return domain.User{}, false, nil
	case err != nil:
		return domain.User{}, false, err
	}
	return user, user.Active, nil
}

// consent returns the request and the user who may accept it, if any.
func (s *Sessions) consent(ctx context.Context, challenge string) (ports.ConsentRequest, domain.User, bool, error) {
	if err := challengeRequired(challenge, "consent_challenge"); err != nil {
		return ports.ConsentRequest{}, domain.User{}, false, err
	}
	request, err := s.deps.Provider.ConsentRequest(ctx, challenge)
	if err != nil || request.ClientID != DashboardClientID {
		return request, domain.User{}, false, err
	}
	user, ok, err := s.activeUser(ctx, request.Subject)
	return request, user, ok, err
}

// ConsentRequest tells what a consent would give.
func (s *Sessions) ConsentRequest(ctx context.Context, challenge string) (ConsentView, error) {
	request, user, ok, err := s.consent(ctx, challenge)
	switch {
	case err != nil:
		return ConsentView{}, err
	case !ok:
		return ConsentView{}, kernel.NewError(kernel.KindForbidden, "This consent cannot be given.")
	}
	return ConsentView{ClientName: request.ClientName, Scopes: domain.ScopesOf(user.Role)}, nil
}

// Consent answers a consent challenge. The rights follow the role that the database has now.
func (s *Sessions) Consent(ctx context.Context, challenge string, accept bool) (string, error) {
	request, user, ok, err := s.consent(ctx, challenge)
	if err != nil {
		return "", err
	}
	if !accept || !ok {
		return s.deps.Provider.RejectConsent(ctx, challenge)
	}
	scopes := domain.ScopesOf(user.Role)
	// Hydra needs the identity token to come back to the dashboard after a logout.
	if slices.Contains(request.Scopes, scopeOpenID) {
		scopes = append(scopes, scopeOpenID)
	}
	return s.deps.Provider.AcceptConsent(ctx, challenge, ports.Grant{
		Scopes: scopes, Audience: s.deps.Audience, Role: string(user.Role),
	})
}

// Logout accepts a logout challenge, which ends the remembered session.
func (s *Sessions) Logout(ctx context.Context, challenge string) (string, error) {
	if err := challengeRequired(challenge, "logout_challenge"); err != nil {
		return "", err
	}
	return s.deps.Provider.AcceptLogout(ctx, challenge)
}

// Me returns the user of a token, when it is still active.
func (s *Sessions) Me(ctx context.Context, actor domain.Principal) (domain.User, error) {
	if err := AuthorizeUser(actor); err != nil {
		return domain.User{}, err
	}
	user, ok, err := s.activeUser(ctx, actor.Subject)
	switch {
	case err != nil:
		return domain.User{}, err
	case !ok:
		return domain.User{}, kernel.NewError(kernel.KindForbidden, "The user is not active.")
	}
	return user, nil
}
