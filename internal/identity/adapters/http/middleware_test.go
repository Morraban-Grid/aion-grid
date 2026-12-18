package httpadapter_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httpadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/http"
	"github.com/Morraban-Grid/aion-grid/internal/identity/app"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/api"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type verifier struct {
	principal domain.Principal
	err       error
}

func (v verifier) Verify(context.Context, string) (domain.Principal, error) {
	return v.principal, v.err
}

type fixture struct {
	router *gin.Engine
	logs   *bytes.Buffer
	called *bool
	client *string
}

func newFixture(v verifier) fixture {
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	router := api.NewRouter(logger, kernel.UUIDv7Generator{})
	called, client := false, ""
	handler := func(c *gin.Context) {
		called = true
		if principal, ok := domain.PrincipalFrom(c.Request.Context()); ok {
			client = principal.ClientID
		}
		c.Status(http.StatusNoContent)
	}
	requirements := []domain.Requirement{
		{Method: "GET", Path: "/api/v1/things/:id", Scope: domain.ScopeTasksRead},
		{Method: "POST", Path: "/api/v1/things", Scope: domain.ScopeTasksWrite},
	}
	group := router.Group("/api/v1", httpadapter.Require(app.NewAuthenticator(v), requirements, logger))
	group.GET("/things/:id", handler)
	group.POST("/things", handler)
	group.GET("/unlisted", handler)
	return fixture{router, logs, &called, &client}
}

func (f fixture) do(method, path, header string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	if header != "" {
		request.Header.Set("Authorization", header)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, request)
	return recorder
}

// AC-014-03
func TestMissingToken(t *testing.T) {
	f := newFixture(verifier{})
	for _, header := range []string{"", "Basic abc", "Bearer"} {
		recorder := f.do("GET", "/api/v1/things/1", header)
		assert.Equal(t, http.StatusUnauthorized, recorder.Code, header)
		assert.Equal(t, "Bearer", recorder.Header().Get("WWW-Authenticate"), header)
		assert.Contains(t, recorder.Body.String(), "urn:aion:problem:unauthenticated")
		assert.Equal(t, "application/problem+json", recorder.Header().Get("Content-Type"))
	}
	assert.False(t, *f.called)
}

// AC-014-04
func TestWrongToken(t *testing.T) {
	f := newFixture(verifier{err: kernel.WrapError(kernel.KindUnauthenticated, "bad token", domain.ReasonExpired)})
	recorder := f.do("GET", "/api/v1/things/1", "Bearer secret-token-value")
	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.Equal(t, `Bearer error="invalid_token"`, recorder.Header().Get("WWW-Authenticate"))
	assert.False(t, *f.called)
	assert.Contains(t, f.logs.String(), "expired", "the reason is logged")
}

// AC-014-05
func TestScopeMissing(t *testing.T) {
	f := newFixture(verifier{principal: domain.Principal{ClientID: "c", Scopes: []string{"tasks:read"}}})
	recorder := f.do("POST", "/api/v1/things", "Bearer t")
	assert.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "tasks:write")
	assert.Equal(t, `Bearer error="insufficient_scope", scope="tasks:write"`, recorder.Header().Get("WWW-Authenticate"))
	assert.False(t, *f.called)

	recorder = f.do("GET", "/api/v1/things/1", "Bearer t")
	assert.Equal(t, http.StatusNoContent, recorder.Code)
	assert.True(t, *f.called)
	assert.Equal(t, "c", *f.client, "the handler can tell the client")
}

// A route without a declared scope is not reachable, even with a good token.
func TestUndeclaredRouteIsRefused(t *testing.T) {
	f := newFixture(verifier{principal: domain.Principal{ClientID: "c", Scopes: []string{"tasks:read", "tasks:write"}}})
	recorder := f.do("GET", "/api/v1/unlisted", "Bearer t")
	assert.Equal(t, http.StatusForbidden, recorder.Code)
	assert.False(t, *f.called)
}

// AC-014-07
func TestKeysUnavailable(t *testing.T) {
	f := newFixture(verifier{err: kernel.WrapError(kernel.KindUnavailable, "no keys", domain.ReasonKeys)})
	recorder := f.do("GET", "/api/v1/things/1", "Bearer t")
	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "urn:aion:problem:unavailable")
	assert.Empty(t, recorder.Header().Get("WWW-Authenticate"))
	assert.False(t, *f.called)
}

// AC-014-09
func TestTheTokenIsNeverLogged(t *testing.T) {
	f := newFixture(verifier{err: kernel.WrapError(kernel.KindUnauthenticated, "bad", domain.ReasonSignature)})
	recorder := f.do("GET", "/api/v1/things/1", "Bearer secret-token-value")
	assert.NotContains(t, f.logs.String(), "secret-token-value")
	assert.NotContains(t, recorder.Body.String(), "secret-token-value")
}

// AC-040-09
func TestAC_040_09_ARouteThatNeedsARole(t *testing.T) {
	for name, c := range map[string]struct {
		principal domain.Principal
		status    int
	}{
		"admin":   {domain.Principal{ClientID: "dashboard", Subject: "u", Role: domain.RoleAdmin}, http.StatusNoContent},
		"viewer":  {domain.Principal{ClientID: "dashboard", Subject: "u", Role: domain.RoleViewer}, http.StatusForbidden},
		"machine": {domain.Principal{ClientID: "c", Subject: "c", Scopes: []string{"tasks:write"}}, http.StatusForbidden},
	} {
		logger := slog.New(slog.DiscardHandler)
		router := api.NewRouter(logger, kernel.UUIDv7Generator{})
		requirements := []domain.Requirement{{Method: "GET", Path: "/api/v1/users", Role: domain.RoleAdmin}}
		group := router.Group("/api/v1", httpadapter.Require(app.NewAuthenticator(verifier{principal: c.principal}), requirements, logger))
		group.GET("/users", func(g *gin.Context) { g.Status(http.StatusNoContent) })
		f := fixture{router: router}
		recorder := f.do("GET", "/api/v1/users", "Bearer t")
		assert.Equal(t, c.status, recorder.Code, name)
		assert.Empty(t, recorder.Header().Get("WWW-Authenticate"), name)
	}
}
