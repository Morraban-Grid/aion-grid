package app_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// hydra is a provider that writes down what it was told.
type hydra struct {
	login   ports.LoginRequest
	consent ports.ConsentRequest
	calls   []string
	grant   ports.Grant
	subject string
	err     error
}

func (h *hydra) done(call string) (string, error) {
	h.calls = append(h.calls, call)
	return "https://next/" + call, h.err
}

func (h *hydra) LoginRequest(context.Context, string) (ports.LoginRequest, error) {
	return h.login, h.err
}

func (h *hydra) AcceptLogin(_ context.Context, _, subject string, remember time.Duration) (string, error) {
	h.subject = subject
	return h.done("accept-login-" + remember.String())
}

func (h *hydra) RejectLogin(context.Context, string) (string, error) { return h.done("reject-login") }

func (h *hydra) ConsentRequest(context.Context, string) (ports.ConsentRequest, error) {
	return h.consent, h.err
}

func (h *hydra) AcceptConsent(_ context.Context, _ string, grant ports.Grant) (string, error) {
	h.grant = grant
	return h.done("accept-consent")
}

func (h *hydra) RejectConsent(context.Context, string) (string, error) {
	return h.done("reject-consent")
}

func (h *hydra) AcceptLogout(context.Context, string) (string, error) { return h.done("accept-logout") }

func (h *hydra) SaveClient(context.Context, ports.DashboardClient) error { return h.err }

// limiter allows until it is told not to, and keeps the keys.
type limiter struct {
	keys  []string
	block bool
	err   error
}

func (l *limiter) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	l.keys = append(l.keys, key)
	return !l.block, 42 * time.Second, l.err
}

// counting is a hasher that knows how many hashes it checked.
type counting struct {
	*memory
	verified []string
}

func (c *counting) Verify(ctx context.Context, hash, password string) (bool, error) {
	c.verified = append(c.verified, hash)
	return c.memory.Verify(ctx, hash, password)
}

type session struct {
	*app.Sessions
	store   *counting
	hydra   *hydra
	limiter *limiter
	admin   domain.User
	viewer  domain.User
}

func sessions(t *testing.T) session {
	t.Helper()
	_, m, admin := setup(t)
	viewer, err := users(m).Create(t.Context(), as(admin), app.NewUser{Email: "v@example.com", Password: password, Role: domain.RoleViewer})
	require.NoError(t, err)
	s := session{store: &counting{memory: m}, hydra: &hydra{}, limiter: &limiter{}, admin: admin, viewer: viewer}
	s.Sessions = app.NewSessions(app.SessionsDependencies{
		Repository: s.store, Hasher: s.store, Provider: s.hydra, Limiter: s.limiter, Audience: "aion-api",
		Logger: slog.New(slog.DiscardHandler),
	})
	return s
}

// AC-041-02, AC-041-03
func TestAC_041_03_Login(t *testing.T) {
	s := sessions(t)
	skip, err := s.LoginSkips(t.Context(), "c")
	require.NoError(t, err)
	assert.False(t, skip)

	next, err := s.Login(t.Context(), app.LoginAttempt{Challenge: "c", Email: " ROOT@example.com ", Password: password, Address: "10.0.0.1"})
	require.NoError(t, err)
	assert.Equal(t, "https://next/accept-login-8h0m0s", next)
	assert.Equal(t, s.admin.ID.String(), s.hydra.subject)
}

// AC-041-04
func TestAC_041_04_EveryFailureLooksTheSame(t *testing.T) {
	s := sessions(t)
	s.store.users[1].Active = false
	var messages []string
	for name, attempt := range map[string]app.LoginAttempt{
		"wrong password": {Email: "root@example.com", Password: "not the password"},
		"unknown email":  {Email: "no@example.com", Password: password},
		"inactive":       {Email: "v@example.com", Password: password},
	} {
		attempt.Challenge = "c"
		before := len(s.store.verified)
		_, err := s.Login(t.Context(), attempt)
		assert.Equal(t, kernel.KindUnauthenticated, kind(err), name)
		assert.Len(t, s.store.verified, before+1, name+": a hash is checked")
		messages = append(messages, err.Error())
	}
	assert.Equal(t, messages[0], messages[1])
	assert.Equal(t, messages[0], messages[2])
	assert.Empty(t, s.hydra.calls)
}

// AC-041-05
func TestAC_041_05_ARememberedLogin(t *testing.T) {
	s := sessions(t)
	s.hydra.login = ports.LoginRequest{Skip: true, Subject: s.viewer.ID.String()}
	next, err := s.Login(t.Context(), app.LoginAttempt{Challenge: "c"})
	require.NoError(t, err)
	assert.Contains(t, next, "accept-login")
	assert.Equal(t, s.viewer.ID.String(), s.hydra.subject)
	assert.Empty(t, s.limiter.keys, "no password, no attempt")

	for _, subject := range []string{s.viewer.ID.String(), uuid.New().String(), "not-an-id"} {
		s.store.users[1].Active = false
		s.hydra.login.Subject = subject
		next, err = s.Login(t.Context(), app.LoginAttempt{Challenge: "c"})
		require.NoError(t, err)
		assert.Contains(t, next, "reject-login", subject)
	}

	s.hydra.login = ports.LoginRequest{}
	for _, attempt := range []app.LoginAttempt{{}, {Email: "a@b.co"}, {Password: password}} {
		attempt.Challenge = "c"
		_, err = s.Login(t.Context(), attempt)
		assert.Equal(t, kernel.KindInvalidInput, kind(err))
	}
}

// AC-041-06
func TestAC_041_06_AttemptsAreLimited(t *testing.T) {
	s := sessions(t)
	attempt := app.LoginAttempt{Challenge: "c", Email: "Root@example.com", Password: password, Address: "10.0.0.1"}
	for _, email := range []string{"Root@example.com", "root@EXAMPLE.com"} {
		attempt.Email = email
		_, err := s.Login(t.Context(), attempt)
		require.NoError(t, err)
	}
	attempt.Address = "10.0.0.2"
	_, err := s.Login(t.Context(), attempt)
	require.NoError(t, err)
	assert.Equal(t, s.limiter.keys[0], s.limiter.keys[1], "the case of the email does not matter")
	assert.NotEqual(t, s.limiter.keys[1], s.limiter.keys[2], "each address counts apart")
	assert.NotContains(t, strings.ToLower(s.limiter.keys[0]), "example")

	s.limiter.block = true
	hashed := len(s.store.verified)
	_, err = s.Login(t.Context(), attempt)
	assert.Equal(t, kernel.KindRateLimited, kind(err))
	var limited *app.TooManyAttempts
	require.ErrorAs(t, err, &limited)
	assert.Equal(t, 42*time.Second, limited.RetryAfter)
	assert.Len(t, s.store.verified, hashed, "a refused attempt is not hashed")

	s.limiter.err = errBroken
	_, err = s.Login(t.Context(), attempt)
	assert.NoError(t, err, "without Redis attempts pass")
}

// AC-041-07
func TestAC_041_07_Consent(t *testing.T) {
	s := sessions(t)
	for _, user := range []domain.User{s.admin, s.viewer} {
		s.hydra.consent = ports.ConsentRequest{ClientID: app.DashboardClientID, ClientName: "Aion dashboard", Subject: user.ID.String()}
		view, err := s.ConsentRequest(t.Context(), "c")
		require.NoError(t, err)
		assert.Equal(t, app.ConsentView{ClientName: "Aion dashboard", Scopes: domain.ScopesOf(user.Role)}, view)
		next, err := s.Consent(t.Context(), "c", true)
		require.NoError(t, err)
		assert.Contains(t, next, "accept-consent")
		assert.Equal(t, ports.Grant{Scopes: domain.ScopesOf(user.Role), Audience: "aion-api", Role: string(user.Role)}, s.hydra.grant)
	}

	s.hydra.consent.Scopes = []string{"openid", "tasks:write"}
	_, err := s.Consent(t.Context(), "c", true)
	require.NoError(t, err)
	assert.Equal(t, append(domain.ScopesOf(domain.RoleViewer), "openid"), s.hydra.grant.Scopes, "openid when asked, never what the role lacks")

	refused := func(accept bool) {
		s.hydra.calls = nil
		next, err := s.Consent(t.Context(), "c", accept)
		require.NoError(t, err)
		assert.Contains(t, next, "reject-consent")
		assert.Equal(t, []string{"reject-consent"}, s.hydra.calls)
	}
	refused(false)
	s.hydra.consent.ClientID = "another-client"
	refused(true)
	_, err = s.ConsentRequest(t.Context(), "c")
	assert.Equal(t, kernel.KindForbidden, kind(err))
	s.hydra.consent.ClientID = app.DashboardClientID
	s.store.users[1].Active = false
	refused(true)
	_, err = s.ConsentRequest(t.Context(), "c")
	assert.Equal(t, kernel.KindForbidden, kind(err))
}

// AC-041-08, AC-041-09
func TestAC_041_08_LogoutAndFailures(t *testing.T) {
	s := sessions(t)
	next, err := s.Logout(t.Context(), "c")
	require.NoError(t, err)
	assert.Equal(t, "https://next/accept-logout", next)

	s.hydra.err = kernel.NewError(kernel.KindUnavailable, "down")
	for _, call := range []func() error{
		func() error { _, err := s.LoginSkips(t.Context(), "c"); return err },
		func() error { _, err := s.Login(t.Context(), app.LoginAttempt{Challenge: "c"}); return err },
		func() error { _, err := s.ConsentRequest(t.Context(), "c"); return err },
		func() error { _, err := s.Consent(t.Context(), "c", true); return err },
		func() error { _, err := s.Logout(t.Context(), "c"); return err },
	} {
		assert.Equal(t, kernel.KindUnavailable, kind(call()))
	}
	for _, call := range []func() error{
		func() error { _, err := s.LoginSkips(t.Context(), ""); return err },
		func() error { _, err := s.Login(t.Context(), app.LoginAttempt{}); return err },
		func() error { _, err := s.ConsentRequest(t.Context(), ""); return err },
		func() error { _, err := s.Consent(t.Context(), "", true); return err },
		func() error { _, err := s.Logout(t.Context(), ""); return err },
	} {
		assert.Equal(t, kernel.KindInvalidInput, kind(call()))
	}
}

// AC-041-10
func TestAC_041_10_Me(t *testing.T) {
	s := sessions(t)
	got, err := s.Me(t.Context(), domain.Principal{Subject: s.viewer.ID.String(), Role: domain.RoleAdmin})
	require.NoError(t, err)
	assert.Equal(t, s.viewer, got, "the role of the database, not of the token")

	s.store.users[1].Active = false
	for _, actor := range []domain.Principal{
		{Subject: s.viewer.ID.String(), Role: domain.RoleViewer},
		{Subject: uuid.New().String(), Role: domain.RoleViewer},
		{Subject: "client", ClientID: "client"},
	} {
		_, err = s.Me(t.Context(), actor)
		assert.Equal(t, kernel.KindForbidden, kind(err))
	}
}
