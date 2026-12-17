package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

const (
	testIssuerName = "https://hydra.test"
	testAudience   = "aion-api"
	// testClient is the client of the tokens that the helpers send.
	testClient = "test-client"
)

// issuer is a fake Hydra: it serves a JWKS and signs tokens (ADR-0095).
type issuer struct {
	key    *rsa.PrivateKey
	server *httptest.Server
}

// sharedIssuer lives as long as the test binary.
var sharedIssuer = sync.OnceValue(func() *issuer {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	body, err := json.Marshal(map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "kid": "test-key", "use": "sig", "alg": "RS256",
		"n": enc(key.N.Bytes()), "e": enc(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		panic(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	return &issuer{key: key, server: server}
})

// tokenWith signs a token for a client; mutate may change the claims.
func tokenWith(t testing.TB, client string, scopes string, mutate func(jwt.MapClaims)) string {
	t.Helper()
	now := time.Now()
	claims := jwt.MapClaims{
		"iss": testIssuerName, "aud": []string{testAudience}, "sub": client, "client_id": client,
		"scope": scopes, "iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	if mutate != nil {
		mutate(claims)
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = "test-key"
	signed, err := token.SignedString(sharedIssuer().key)
	require.NoError(t, err)
	return signed
}

// fullToken may read and write tasks.
func fullToken(t testing.TB) string {
	return tokenWith(t, testClient, "tasks:read tasks:write dlq:read dlq:write schedules:read schedules:write queues:read queues:write workers:read events:read", nil)
}

// getAs reads a path with the given Authorization header, which may be empty.
func getAs(t testing.TB, base, path, authorization string) (int, string, http.Header) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, base+path, nil)
	require.NoError(t, err)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	client := http.Client{Timeout: 30 * time.Second}
	response, err := client.Do(request)
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body), response.Header
}
