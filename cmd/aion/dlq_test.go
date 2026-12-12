package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dlqCall sends a request with a token that has the scopes, and returns the status and the body.
func dlqCall(t testing.TB, method, base, path, scopes, body string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(method, base+"/api/v1"+path, strings.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	if scopes != "" {
		request.Header.Set("Authorization", "Bearer "+tokenWith(t, testClient, scopes, nil))
	}
	response, err := (&http.Client{Timeout: 60 * time.Second}).Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	var text strings.Builder
	buffer := make([]byte, 4096)
	for {
		n, err := response.Body.Read(buffer)
		text.Write(buffer[:n])
		if err != nil {
			break
		}
	}
	return response.StatusCode, text.String()
}

// AC-027-12
func TestAC_027_12_DatabaseDown(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	id := uuid.NewV7().String()
	for name, call := range map[string]func() (int, string){
		"list": func() (int, string) { return dlqCall(t, http.MethodGet, base, "/dlq", "dlq:read", "") },
		"retry": func() (int, string) {
			return dlqCall(t, http.MethodPost, base, "/dlq/retry", "dlq:write", `{"ids":["`+id+`"]}`)
		},
		"discard": func() (int, string) {
			return dlqCall(t, http.MethodPost, base, "/dlq/discard", "dlq:write", `{"filter":{}}`)
		},
	} {
		status, body := call()
		assert.Equal(t, 500, status, name)
		assert.Contains(t, body, "urn:aion:problem:internal", name)
		for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
			assert.NotContains(t, body, secret, name)
		}
	}
}

// AC-027-11
func TestAC_027_11_TheScopesProtectTheDLQ(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/dlq", ""},
		{http.MethodPost, "/dlq/retry", `{"filter":{}}`},
		{http.MethodPost, "/dlq/discard", `{"filter":{}}`},
	} {
		name := c.method + " " + c.path
		status, body := dlqCall(t, c.method, base, c.path, "", c.body)
		assert.Equal(t, 401, status, name+" without a token")
		assert.Contains(t, body, "urn:aion:problem:unauthenticated", name)
		wrong := "tasks:read tasks:write"
		if c.method == http.MethodGet {
			wrong += " dlq:write"
		} else {
			wrong += " dlq:read"
		}
		status, body = dlqCall(t, c.method, base, c.path, wrong, c.body)
		assert.Equal(t, 403, status, name+" without its scope")
		assert.Contains(t, body, "urn:aion:problem:forbidden", name)
	}
}
