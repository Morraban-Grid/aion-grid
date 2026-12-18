package httpadapter_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type sessionsFake struct {
	attempt   app.LoginAttempt
	challenge string
	accept    bool
	err       error
}

func (f *sessionsFake) LoginSkips(_ context.Context, challenge string) (bool, error) {
	f.challenge = challenge
	return true, f.err
}

func (f *sessionsFake) Login(_ context.Context, attempt app.LoginAttempt) (string, error) {
	f.attempt = attempt
	return "https://next", f.err
}

func (f *sessionsFake) ConsentRequest(context.Context, string) (app.ConsentView, error) {
	return app.ConsentView{ClientName: "Aion dashboard", Scopes: []string{"tasks:read"}}, f.err
}

func (f *sessionsFake) Consent(_ context.Context, challenge string, accept bool) (string, error) {
	f.challenge, f.accept = challenge, accept
	return "https://next", f.err
}

func (f *sessionsFake) Logout(_ context.Context, challenge string) (string, error) {
	f.challenge = challenge
	return "https://next", f.err
}

func (f *sessionsFake) Me(context.Context, domain.Principal) (domain.User, error) {
	return domain.User{ID: uuid.MustParse("018f0000-0000-7000-8000-000000000001"), Email: "a@b.co", Role: domain.RoleViewer}, f.err
}

// others gives the handler the rest of the server interface, one level deeper.
type others struct{ api.StrictServerInterface }

// sessionsServer mounts the handler as the composition root does, without the authentication:
// /auth/me gets a principal that the test puts in the header X-User.
func sessionsServer(fake *sessionsFake) *gin.Engine {
	handler := httpadapter.NewSessions(fake)
	router := api.NewRouter(slog.New(slog.DiscardHandler), kernel.UUIDv7Generator{})
	api.Register(router, struct {
		others
		*httpadapter.Sessions
	}{Sessions: handler}, func(c *gin.Context) {
		if c.GetHeader("X-User") != "" {
			c.Request = c.Request.WithContext(domain.WithPrincipal(c.Request.Context(), domain.Principal{Subject: "s", Role: domain.RoleViewer}))
		}
	}, handler.ReadBody)
	return router
}

func send(router *gin.Engine, method, path, contentType, body string, header ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(header); i += 2 {
		request.Header.Set(header[i], header[i+1])
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// AC-041-02, AC-041-03, AC-041-07, AC-041-08, AC-041-10
func TestAC_041_03_Routes(t *testing.T) {
	fake := &sessionsFake{}
	router := sessionsServer(fake)
	const jsonType = "application/json"

	got := send(router, "GET", "/api/v1/auth/login?login_challenge=abc", "", "")
	assert.JSONEq(t, `{"skip":true}`, got.Body.String())
	assert.Equal(t, "abc", fake.challenge)
	assert.Equal(t, "no-store", got.Header().Get("Cache-Control"))

	got = send(router, "POST", "/api/v1/auth/login", jsonType, `{"login_challenge":"c","email":"a@b.co","password":"secret-password"}`)
	assert.Equal(t, 200, got.Code, got.Body.String())
	assert.JSONEq(t, `{"redirect_to":"https://next"}`, got.Body.String())
	assert.Equal(t, app.LoginAttempt{Challenge: "c", Email: "a@b.co", Password: "secret-password", Address: "192.0.2.1"}, fake.attempt)

	got = send(router, "GET", "/api/v1/auth/consent?consent_challenge=c", "", "")
	assert.JSONEq(t, `{"client_name":"Aion dashboard","scopes":["tasks:read"]}`, got.Body.String())
	got = send(router, "POST", "/api/v1/auth/consent", jsonType, `{"consent_challenge":"d","accept":true}`)
	assert.Equal(t, 200, got.Code)
	assert.True(t, fake.accept)
	got = send(router, "POST", "/api/v1/auth/logout", jsonType, `{"logout_challenge":"o"}`)
	assert.Equal(t, 200, got.Code)
	assert.Equal(t, "o", fake.challenge)

	got = send(router, "GET", "/api/v1/auth/me", "", "", "X-User", "1")
	assert.JSONEq(t, `{"id":"018f0000-0000-7000-8000-000000000001","email":"a@b.co","role":"viewer"}`, got.Body.String())
}

// AC-041-06, AC-041-09, AC-041-14
func TestAC_041_09_WhatIsRefused(t *testing.T) {
	fake := &sessionsFake{}
	router := sessionsServer(fake)
	const jsonType = "application/json"
	for name, c := range map[string]struct {
		contentType, path, body string
		status                  int
	}{
		"a form":            {"application/x-www-form-urlencoded", "login", "email=a", 400},
		"no content type":   {"", "login", "{}", 400},
		"not an object":     {jsonType, "login", `[1]`, 400},
		"unknown field":     {jsonType, "login", `{"remember":true}`, 422},
		"not a string":      {jsonType, "login", `{"password":12345}`, 422},
		"accept is missing": {jsonType, "consent", `{"consent_challenge":"c"}`, 422},
		"accept is text":    {jsonType, "consent", `{"accept":"true"}`, 422},
		"too large":         {jsonType, "logout", `{"logout_challenge":"` + strings.Repeat("x", 20_000) + `"}`, 413},
	} {
		got := send(router, "POST", "/api/v1/auth/"+c.path, c.contentType, c.body)
		assert.Equal(t, c.status, got.Code, name)
		assert.NotContains(t, got.Body.String(), "12345", name)
		assert.Empty(t, got.Header().Get("Access-Control-Allow-Origin"), name)
	}
	assert.Zero(t, fake.attempt)

	for status, err := range map[int]error{
		http.StatusTooManyRequests:    &app.TooManyAttempts{RetryAfter: 1500 * time.Millisecond},
		http.StatusNotFound:           kernel.NewError(kernel.KindNotFound, "no"),
		http.StatusConflict:           kernel.NewError(kernel.KindConflict, "used"),
		http.StatusServiceUnavailable: kernel.NewError(kernel.KindUnavailable, "down"),
	} {
		fake.err = err
		got := send(router, "POST", "/api/v1/auth/login", jsonType, `{"login_challenge":"c","password":"secret-password"}`)
		assert.Equal(t, status, got.Code)
		assert.NotContains(t, got.Body.String(), "secret-password")
		if status == http.StatusTooManyRequests {
			assert.Equal(t, "2", got.Header().Get("Retry-After"))
		}
	}
}
