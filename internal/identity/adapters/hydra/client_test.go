package hydraadapter_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hydraadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/hydra"
	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

type call struct {
	method, path, query string
	body                map[string]any
}

// server answers every request with the status and the body, and keeps the calls.
func server(t *testing.T, status func(*http.Request) int, answer string) (*hydraadapter.Client, *[]call) {
	t.Helper()
	calls := &[]call{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := call{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		if content, _ := io.ReadAll(r.Body); len(content) > 0 {
			assert.NoError(t, json.Unmarshal(content, &got.body))
		}
		*calls = append(*calls, got)
		w.WriteHeader(status(r))
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(fake.Close)
	return hydraadapter.New(fake.URL + "/"), calls
}

func always(status int) func(*http.Request) int { return func(*http.Request) int { return status } }

// AC-041-02, AC-041-03, AC-041-07, AC-041-08
func TestAC_041_03_TheAdminAPI(t *testing.T) {
	client, calls := server(t, always(http.StatusOK), `{"redirect_to":"https://next","skip":true,"subject":"s",
		"client":{"client_id":"c1","client_name":"Name"},"requested_scope":["openid"]}`)
	ctx := t.Context()

	login, err := client.LoginRequest(ctx, "a b&c")
	require.NoError(t, err)
	assert.Equal(t, ports.LoginRequest{Skip: true, Subject: "s"}, login)
	consent, err := client.ConsentRequest(ctx, "x")
	require.NoError(t, err)
	assert.Equal(t, ports.ConsentRequest{ClientID: "c1", ClientName: "Name", Subject: "s", Scopes: []string{"openid"}}, consent)

	for _, answer := range []func() (string, error){
		func() (string, error) { return client.AcceptLogin(ctx, "l", "user", 8*time.Hour) },
		func() (string, error) { return client.RejectLogin(ctx, "l") },
		func() (string, error) {
			return client.AcceptConsent(ctx, "c", ports.Grant{Scopes: []string{"tasks:read"}, Audience: "aion-api", Role: "viewer"})
		},
		func() (string, error) { return client.RejectConsent(ctx, "c") },
		func() (string, error) { return client.AcceptLogout(ctx, "o") },
	} {
		next, err := answer()
		require.NoError(t, err)
		assert.Equal(t, "https://next", next)
	}

	got := *calls
	require.Len(t, got, 7)
	assert.Equal(t, "/admin/oauth2/auth/requests/login", got[0].path)
	assert.Equal(t, "login_challenge=a+b%26c", got[0].query)
	assert.Equal(t, "/admin/oauth2/auth/requests/login/accept", got[2].path)
	assert.Equal(t, map[string]any{"subject": "user", "remember": true, "remember_for": float64(28800)}, got[2].body)
	assert.Equal(t, "/admin/oauth2/auth/requests/login/reject", got[3].path)
	assert.Equal(t, "access_denied", got[3].body["error"])
	assert.Equal(t, map[string]any{
		"grant_scope":                 []any{"tasks:read"},
		"grant_access_token_audience": []any{"aion-api"},
		"session": map[string]any{
			"access_token": map[string]any{"role": "viewer"},
		},
		"remember": false,
	}, got[4].body)
	assert.Equal(t, "/admin/oauth2/auth/requests/consent/reject", got[5].path)
	assert.Equal(t, "/admin/oauth2/auth/requests/logout/accept", got[6].path)
	assert.Equal(t, "logout_challenge=o", got[6].query)
}

// AC-041-09
func TestAC_041_09_FailuresOfHydra(t *testing.T) {
	for status, kind := range map[int]kernel.Kind{
		http.StatusNotFound: kernel.KindNotFound, http.StatusConflict: kernel.KindConflict,
		http.StatusGone: kernel.KindConflict, http.StatusInternalServerError: kernel.KindUnavailable,
		http.StatusBadRequest: kernel.KindUnavailable,
	} {
		client, _ := server(t, always(status), `{"error":"secret detail"}`)
		_, err := client.LoginRequest(t.Context(), "c")
		assert.Equal(t, kind, kernel.KindOf(err), status)
		assert.NotContains(t, err.Error(), "secret detail")
	}
	client, _ := server(t, always(http.StatusOK), "not json")
	_, err := client.AcceptLogout(t.Context(), "c")
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
	_, err = hydraadapter.New("http://127.0.0.1:1").LoginRequest(t.Context(), "c")
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
}

// AC-041-01
func TestAC_041_01_SaveClient(t *testing.T) {
	client := ports.DashboardClient{
		ID: "aion-dashboard", Name: "Aion dashboard", RedirectURI: "http://x/auth/callback", PostLogoutURI: "http://x/",
		Scopes: []string{"openid", "tasks:read"}, Audience: "aion-api", AccessTokenLifespan: 15 * time.Minute,
	}
	hydra, calls := server(t, always(http.StatusOK), `{}`)
	require.NoError(t, hydra.SaveClient(t.Context(), client))
	require.Len(t, *calls, 1)
	got := (*calls)[0]
	assert.Equal(t, "PUT /admin/clients/aion-dashboard", got.method+" "+got.path)
	assert.Equal(t, "none", got.body["token_endpoint_auth_method"])
	assert.Equal(t, "openid tasks:read", got.body["scope"])
	assert.Equal(t, []any{"authorization_code"}, got.body["grant_types"])
	assert.Equal(t, "15m0s", got.body["authorization_code_grant_access_token_lifespan"])

	hydra, calls = server(t, func(r *http.Request) int {
		if r.Method == http.MethodPut {
			return http.StatusNotFound
		}
		return http.StatusCreated
	}, `{}`)
	require.NoError(t, hydra.SaveClient(t.Context(), client))
	require.Len(t, *calls, 2)
	assert.Equal(t, "POST /admin/clients", (*calls)[1].method+" "+(*calls)[1].path)

	hydra, _ = server(t, always(http.StatusInternalServerError), `{}`)
	assert.Error(t, hydra.SaveClient(t.Context(), client))
}
