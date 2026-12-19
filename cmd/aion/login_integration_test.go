//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	hydraPublic = "http://localhost:5173" // the issuer of deploy/hydra/hydra.yml: the dashboard, which forwards
	dashboard   = "http://localhost:5173"
	allScopes   = "openid tasks:read tasks:write dlq:read dlq:write schedules:read schedules:write " +
		"audit:read queues:read queues:write workers:read events:read"
)

// startHydra runs Hydra with the settings of the repository and returns its public and admin addresses.
func startHydra(t *testing.T) (string, string) {
	t.Helper()
	ctx := context.Background()
	config, err := filepath.Abs("../../deploy/hydra/hydra.yml")
	require.NoError(t, err)
	container, err := testcontainers.Run(ctx, "oryd/hydra:v26.2.0",
		testcontainers.WithEnv(map[string]string{
			"DSN": "memory", "SECRETS_SYSTEM": "a-secret-only-for-this-test-run", "SQA_OPT_OUT": "true",
		}),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath: config, ContainerFilePath: "/etc/hydra/hydra.yml", FileMode: 0o644,
		}),
		testcontainers.WithCmd("serve", "all", "--dev", "-c", "/etc/hydra/hydra.yml"),
		testcontainers.WithExposedPorts("4444/tcp", "4445/tcp"),
		testcontainers.WithWaitStrategy(
			wait.ForHTTP("/health/ready").WithPort("4444/tcp"), wait.ForHTTP("/health/ready").WithPort("4445/tcp")),
	)
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	public, err := container.PortEndpoint(ctx, "4444/tcp", "http")
	require.NoError(t, err)
	admin, err := container.PortEndpoint(ctx, "4445/tcp", "http")
	require.NoError(t, err)
	return public, admin
}

// toContainer sends what goes to the issuer to the port that the container got, so that the
// browser and the tokens see the real address.
type toContainer struct{ host string }

func (t toContainer) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "localhost:5173" {
		r = r.Clone(r.Context())
		r.URL.Host, r.Host = t.host, "localhost:5173"
	}
	return http.DefaultTransport.RoundTrip(r)
}

// browser is a person with cookies who reads each redirect.
type browser struct {
	t      *testing.T
	client *http.Client
	api    string
	seen   []string // every answer of the API, to check that none has a secret
}

func newBrowser(t *testing.T, public, api string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	address, err := url.Parse(public)
	require.NoError(t, err)
	return &browser{t: t, api: api, client: &http.Client{
		Jar: jar, Transport: toContainer{address.Host},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// follow opens a page of Hydra and returns where it sends the browser.
func (b *browser) follow(address string) *url.URL {
	b.t.Helper()
	response, err := b.client.Get(address)
	require.NoError(b.t, err)
	defer func() { _ = response.Body.Close() }()
	content, _ := io.ReadAll(response.Body)
	next, err := response.Location()
	require.NoError(b.t, err, "%d %s", response.StatusCode, content)
	require.Empty(b.t, next.Query().Get("error"), next.Query().Get("error_description"))
	return next
}

// call sends a request to the API.
func (b *browser) call(method, path, token, body string) (int, string, http.Header) {
	b.t.Helper()
	request, err := http.NewRequest(method, b.api+"/api/v1"+path, strings.NewReader(body))
	require.NoError(b.t, err)
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if method == "POST" && path == "/tasks" {
		request.Header.Set("Idempotency-Key", "from-the-dashboard")
	}
	response, err := http.DefaultClient.Do(request)
	require.NoError(b.t, err)
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	require.NoError(b.t, err)
	b.seen = append(b.seen, string(content))
	return response.StatusCode, string(content), response.Header
}

// redirect posts an answer to a challenge and returns where Hydra wants the browser.
func (b *browser) redirect(path string, body map[string]any) string {
	b.t.Helper()
	encoded, err := json.Marshal(body)
	require.NoError(b.t, err)
	status, content, _ := b.call("POST", path, "", string(encoded))
	require.Equal(b.t, 200, status, content)
	var answer struct {
		RedirectTo string `json:"redirect_to"`
	}
	require.NoError(b.t, json.Unmarshal([]byte(content), &answer))
	return answer.RedirectTo
}

type tokens struct {
	Access    string `json:"access_token"`
	ID        string `json:"id_token"`
	Refresh   string `json:"refresh_token"`
	ExpiresIn int    `json:"expires_in"`
}

// logIn walks the whole flow. With an empty password Hydra has to know the user already.
func (b *browser) logIn(email, password string) tokens {
	b.t.Helper()
	const verifier = "a-code-verifier-that-is-long-enough-for-pkce-0123456789"
	challenge := sha256.Sum256([]byte(verifier))
	login := b.follow(hydraPublic + "/oauth2/auth?" + url.Values{
		"client_id": {"aion-dashboard"}, "response_type": {"code"}, "scope": {allScopes}, "audience": {testAudience},
		"redirect_uri": {dashboard + "/auth/callback"}, "state": {"state-of-the-dashboard"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}.Encode())
	require.Equal(b.t, "/auth/login", login.Path)
	id := login.Query().Get("login_challenge")

	status, content, _ := b.call("GET", "/auth/login?login_challenge="+url.QueryEscape(id), "", "")
	require.Equal(b.t, 200, status, content)
	answer := map[string]any{"login_challenge": id}
	if password == "" {
		require.JSONEq(b.t, `{"skip":true}`, content)
	} else {
		require.JSONEq(b.t, `{"skip":false}`, content)
		answer["email"], answer["password"] = email, password
	}
	consent := b.follow(b.redirect("/auth/login", answer))
	require.Equal(b.t, "/auth/consent", consent.Path)
	id = consent.Query().Get("consent_challenge")
	status, content, _ = b.call("GET", "/auth/consent?consent_challenge="+url.QueryEscape(id), "", "")
	require.Equal(b.t, 200, status, content)
	assert.Contains(b.t, content, "Aion dashboard")

	callback := b.follow(b.redirect("/auth/consent", map[string]any{"consent_challenge": id, "accept": true}))
	require.Equal(b.t, "/auth/callback", callback.Path)
	response, err := b.client.PostForm(hydraPublic+"/oauth2/token", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {"aion-dashboard"}, "code": {callback.Query().Get("code")},
		"redirect_uri": {dashboard + "/auth/callback"}, "code_verifier": {verifier},
	})
	require.NoError(b.t, err)
	defer func() { _ = response.Body.Close() }()
	var got tokens
	require.Equal(b.t, 200, response.StatusCode)
	require.NoError(b.t, json.NewDecoder(response.Body).Decode(&got))
	return got
}

// AC-041-01, AC-041-03, AC-041-05, AC-041-07, AC-041-08, AC-041-10 to AC-041-14
func TestAC_041_13_TheWholeFlow(t *testing.T) {
	rig := newRelayRig(t)
	public, admin := startHydra(t)
	values := rig.values(map[string]string{
		"AION_HYDRA_ADMIN_URL": admin, "AION_AUTH_ISSUER": hydraPublic,
		"AION_AUTH_JWKS_URL": public + "/.well-known/jwks.json",
	})
	command := func(args ...string) string {
		var stdout, stderr bytes.Buffer
		require.Equal(t, 0, run(t.Context(), args, lookup(values), &stdout, &stderr), stdout.String()+stderr.String())
		return stdout.String()
	}
	command("admin", "dashboard-client")
	command("admin", "dashboard-client") // the second time it updates it
	const password = "a very long passphrase"
	useConsole(t, &fakeConsole{line: password})
	command("admin", "create", "--email", "root@example.com")

	api, logs := startAPI(t, values)
	root := newBrowser(t, public, api)
	admins := root.logIn("root@example.com", password)
	assert.InDelta(t, 900, admins.ExpiresIn, 5)
	assert.Empty(t, admins.Refresh)

	status, me, headers := root.call("GET", "/auth/me", admins.Access, "")
	require.Equal(t, 200, status, me)
	assert.Contains(t, me, `"role":"admin"`)
	assert.Equal(t, "40", headers.Get("RateLimit-Limit"), "the limit of a person")
	id := userID(t, me)

	status, content, _ := root.call("POST", "/tasks", admins.Access, `{"type":"chaos.run","payload":{"sleep_ms":1}}`)
	require.Equal(t, 202, status, content)
	assert.Equal(t, id, rig.text(t, `select client_id from tasks`))
	assert.Equal(t, id, rig.text(t, `select client_id from idempotency_keys`))
	assert.Equal(t, id, rig.text(t, `select distinct actor from audit_log where entity = 'task'`))

	status, content, _ = root.call("POST", "/users", admins.Access,
		`{"email":"viewer@example.com","password":"`+password+`","role":"viewer"}`)
	require.Equal(t, 201, status, content)

	other := newBrowser(t, public, api)
	viewer := other.logIn("viewer@example.com", password)
	for path, want := range map[string]int{"/tasks": 200, "/queues": 200, "/workers": 200, "/audit": 403, "/users": 403} {
		status, content, _ = other.call("GET", path, viewer.Access, "")
		assert.Equal(t, want, status, "%s %s", path, content)
	}
	status, content, _ = other.call("POST", "/tasks", viewer.Access, `{"type":"chaos.run","payload":{}}`)
	assert.Equal(t, 403, status, content)

	// The session is remembered: no password the second time.
	again := root.logIn("", "")
	status, _, _ = root.call("GET", "/audit", again.Access, "")
	assert.Equal(t, 200, status)

	logout := root.follow(hydraPublic + "/oauth2/sessions/logout?" + url.Values{
		"id_token_hint": {again.ID}, "post_logout_redirect_uri": {dashboard + "/"},
	}.Encode())
	require.Equal(t, "/auth/logout", logout.Path)
	back := root.follow(root.redirect("/auth/logout", map[string]any{"logout_challenge": logout.Query().Get("logout_challenge")}))
	assert.Equal(t, dashboard+"/", back.String())
	root.logIn("root@example.com", password) // asks for the password again

	for _, secret := range []string{password, admins.Access, viewer.Access, admins.ID} {
		assert.NotContains(t, logs.String(), secret)
		for _, seen := range append(root.seen, other.seen...) {
			assert.NotContains(t, seen, secret)
		}
	}
	assert.NotContains(t, logs.String(), "example.com")
}
