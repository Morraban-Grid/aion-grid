package main

import (
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/Morraban-Grid/aion-grid/internal/audit"
	"github.com/Morraban-Grid/aion-grid/internal/execution"
	"github.com/Morraban-Grid/aion-grid/internal/identity"
	"github.com/Morraban-Grid/aion-grid/internal/platform"
	"github.com/Morraban-Grid/aion-grid/internal/scheduling"
	"github.com/Morraban-Grid/aion-grid/internal/tasks"
)

// route is an endpoint of the contract with the scope it needs.
type route struct{ method, path, scope string }

func routes() []route {
	id := uuid.NewV7().String()
	return []route{
		{"POST", "/api/v1/tasks", "tasks:write"},
		{"GET", "/api/v1/tasks", "tasks:read"},
		{"GET", "/api/v1/tasks/" + id, "tasks:read"},
		{"GET", "/api/v1/tasks/" + id + "/executions", "tasks:read"},
		{"GET", "/api/v1/task-types", "tasks:read"},
	}
}

// call sends a request with the given Authorization header and a large invalid body for POST.
func call(t *testing.T, base string, r route, authorization string) (int, string, http.Header) {
	t.Helper()
	if r.method == "GET" {
		return getAs(t, base, r.path, authorization)
	}
	request, err := http.NewRequest(r.method, base+r.path, strings.NewReader("{not json"+strings.Repeat("x", 1<<20)))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body), response.Header
}

// AC-014-03, AC-014-06: the answer comes before the body, the parameters and the database.
func TestAC_014_03_MissingToken(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	for _, r := range routes() {
		for _, header := range []string{"", "Basic dXNlcjpwYXNz", "Bearer", "Bearer a b", "Bearer not.a.token"} {
			status, body, headers := call(t, base, r, header)
			assert.Equal(t, 401, status, "%s %s %q: %s", r.method, r.path, header, body)
			assert.Contains(t, headers.Get("WWW-Authenticate"), "Bearer")
			assert.Contains(t, body, "urn:aion:problem:unauthenticated")
		}
	}
	// A bad query is not read either.
	status, _, _ := getAs(t, base, "/api/v1/tasks?limit=0&status=x", "")
	assert.Equal(t, 401, status)
}

// AC-014-04
func TestAC_014_04_BadTokens(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	for name, token := range map[string]string{
		"expired":        tokenWith(t, "c", "tasks:read tasks:write", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }),
		"other issuer":   tokenWith(t, "c", "tasks:read tasks:write", func(c jwt.MapClaims) { c["iss"] = "https://evil.test" }),
		"other audience": tokenWith(t, "c", "tasks:read tasks:write", func(c jwt.MapClaims) { c["aud"] = "other" }),
		"no client":      tokenWith(t, "c", "tasks:read tasks:write", func(c jwt.MapClaims) { delete(c, "client_id") }),
		"altered":        strings.Replace(fullToken(t), ".", ".x", 1),
	} {
		for _, r := range routes() {
			status, _, headers := call(t, base, r, "Bearer "+token)
			assert.Equal(t, 401, status, "%s: %s %s", name, r.method, r.path)
			assert.Contains(t, headers.Get("WWW-Authenticate"), `error="invalid_token"`)
		}
	}
}

// AC-014-05
func TestAC_014_05_Scopes(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	for _, r := range routes() {
		other := "tasks:write"
		if r.scope == "tasks:write" {
			other = "tasks:read"
		}
		for _, scopes := range []string{other, "", "tasks:readwrite tasks"} {
			status, body, headers := call(t, base, r, "Bearer "+tokenWith(t, "c", scopes, nil))
			assert.Equal(t, 403, status, "%s %s with %q", r.method, r.path, scopes)
			assert.Contains(t, body, r.scope)
			assert.Contains(t, headers.Get("WWW-Authenticate"), `error="insufficient_scope"`)
		}
	}
}

// AC-014-07: Hydra does not answer and no key is known.
func TestAC_014_07_KeysDown(t *testing.T) {
	base, _ := startAPI(t, settings(map[string]string{"AION_AUTH_JWKS_URL": "http://127.0.0.1:1/jwks"}))
	for _, r := range routes() {
		status, body, _ := call(t, base, r, "Bearer "+fullToken(t))
		assert.Equal(t, 503, status, "%s %s", r.method, r.path)
		assert.Contains(t, body, "urn:aion:problem:unavailable")
		assert.NotContains(t, body, "127.0.0.1")
	}
}

// AC-014-08
func TestAC_014_08_PublicHealth(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	status, body, _ := getAs(t, base, "/healthz", "")
	assert.Equal(t, 200, status)
	assert.Contains(t, body, `"ok"`)
	status, _, _ = getAs(t, base, "/readyz", "")
	assert.Equal(t, 503, status, "readiness answers, and says that the database is not there")
	status, _, _ = getAs(t, base, "/api/v1/missing", "")
	assert.Equal(t, 404, status)
}

// AC-014-09
func TestAC_014_09_NoLeaks(t *testing.T) {
	base, logs := startAPI(t, settings(map[string]string{"AION_LOG_LEVEL": "debug"}))
	good := fullToken(t)
	expired := tokenWith(t, "c", "tasks:read", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() })
	readOnly := tokenWith(t, "reader", "tasks:read", nil)
	var bodies []string
	for _, header := range []string{"Bearer " + expired, "Bearer " + readOnly, "Bearer " + good} {
		for _, r := range routes() {
			_, body, _ := call(t, base, r, header)
			bodies = append(bodies, body)
		}
	}
	for _, token := range []string{good, expired, readOnly} {
		for _, body := range bodies {
			assert.NotContains(t, body, token)
			assert.NotContains(t, body, sharedIssuer().server.URL)
		}
		for _, part := range strings.Split(token, ".") {
			assert.NotContains(t, logs.String(), part, "the token is not logged, not even a part of it")
		}
	}
	assert.Contains(t, logs.String(), "expired", "the reason of a refusal is logged")
}

// AC-014-10: the scopes of the code are the ones of the contract.
func TestAC_014_10_ScopesMatchContract(t *testing.T) {
	raw, err := os.ReadFile("../../api/openapi.yaml")
	require.NoError(t, err)
	var document struct {
		Paths map[string]map[string]struct {
			Security []map[string][]string `yaml:"security"`
		} `yaml:"paths"`
		Components struct {
			SecuritySchemes map[string]struct {
				Type   string `yaml:"type"`
				Scheme string `yaml:"scheme"`
			} `yaml:"securitySchemes"`
		} `yaml:"components"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &document))
	assert.Equal(t, "http", document.Components.SecuritySchemes["bearerAuth"].Type)
	assert.Equal(t, "bearer", document.Components.SecuritySchemes["bearerAuth"].Scheme)

	want := map[string]string{}
	for path, operations := range document.Paths {
		for method, operation := range operations {
			require.NotNil(t, operation.Security, "%s %s needs its security", method, path)
			scopes := []string{"public"} // an empty list: no token
			if len(operation.Security) > 0 {
				require.Len(t, operation.Security, 1, "%s %s", method, path)
				scopes = operation.Security[0]["bearerAuth"]
				require.Len(t, scopes, 1, "%s %s", method, path)
			}
			ginPath := "/api/v1" + strings.NewReplacer("{id}", ":id", "{name}", ":name").Replace(path)
			want[strings.ToUpper(method)+" "+ginPath] = scopes[0]
		}
	}
	got := map[string]string{}
	for _, requirement := range slices.Concat(tasks.Scopes(), scheduling.Scopes(), audit.Scopes(), execution.Scopes(), platform.Scopes(), identity.UserScopes(), identity.SessionScopes()) {
		need := requirement.Scope
		if requirement.Role != "" {
			need = "role:" + string(requirement.Role) // a role of a user, not a scope (ADR-0137)
		}
		switch {
		case requirement.Public:
			need = "public"
		case requirement.AnyUser:
			need = "role:any"
		}
		got[requirement.Method+" "+requirement.Path] = need
	}
	assert.Equal(t, want, got)
}
