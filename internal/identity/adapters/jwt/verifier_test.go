package jwtadapter_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	jwtadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/jwt"
	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	issuer   = "https://hydra.test"
	audience = "aion-api"
)

var start = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// hydra is a fake issuer: it serves a JWKS and signs tokens.
type hydra struct {
	t      *testing.T
	server *httptest.Server
	rsa    *rsa.PrivateKey
	ec     *ecdsa.PrivateKey
	hits   atomic.Int32
	mu     sync.Mutex
	body   []byte
	status int
}

func newHydra(t *testing.T) *hydra {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	h := &hydra{t: t, rsa: rsaKey, ec: ecKey, status: http.StatusOK}
	h.publish(map[string]any{"kid": "rsa-1", "key": &rsaKey.PublicKey}, map[string]any{"kid": "ec-1", "key": &ecKey.PublicKey})
	h.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h.hits.Add(1)
		h.mu.Lock()
		defer h.mu.Unlock()
		w.WriteHeader(h.status)
		_, _ = w.Write(h.body)
	}))
	t.Cleanup(h.server.Close)
	return h
}

func b64(value []byte) string { return base64.RawURLEncoding.EncodeToString(value) }

// publish sets the keys of the JWKS: each entry has "kid" and "key" (a public key).
func (h *hydra) publish(entries ...map[string]any) {
	var keys []map[string]any
	for _, entry := range entries {
		switch key := entry["key"].(type) {
		case *rsa.PublicKey:
			keys = append(keys, map[string]any{"kty": "RSA", "kid": entry["kid"], "use": "sig", "alg": "RS256",
				"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes())})
		case *ecdsa.PublicKey:
			point, err := key.Bytes()
			require.NoError(h.t, err)
			keys = append(keys, map[string]any{"kty": "EC", "kid": entry["kid"], "use": "sig", "crv": "P-256",
				"x": b64(point[1:33]), "y": b64(point[33:])})
		}
	}
	body, err := json.Marshal(map[string]any{"keys": keys})
	require.NoError(h.t, err)
	h.set(http.StatusOK, body)
}

func (h *hydra) set(status int, body []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.status, h.body = status, body
}

func claims(mutate func(jwt.MapClaims)) jwt.MapClaims {
	result := jwt.MapClaims{
		"iss": issuer, "aud": []string{audience}, "sub": "client-1", "client_id": "client-1",
		"scope": "tasks:read tasks:write", "exp": start.Add(time.Hour).Unix(), "iat": start.Unix(), "nbf": start.Unix(),
	}
	if mutate != nil {
		mutate(result)
	}
	return result
}

func sign(t *testing.T, method jwt.SigningMethod, kid string, key any, content jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(method, content)
	if kid != "" {
		token.Header["kid"] = kid
	}
	signed, err := token.SignedString(key)
	require.NoError(t, err)
	return signed
}

func (h *hydra) token(mutate func(jwt.MapClaims)) string {
	return sign(h.t, jwt.SigningMethodRS256, "rsa-1", h.rsa, claims(mutate))
}

func newVerifier(h *hydra) (*jwtadapter.Verifier, *clock) {
	c := &clock{now: start}
	return jwtadapter.New(jwtadapter.Config{
		Issuer: issuer, Audience: audience, JWKSURL: h.server.URL, Client: h.server.Client(), Clock: c,
	}), c
}

// AC-014-01
func TestVerifyAcceptsAGoodToken(t *testing.T) {
	h := newHydra(t)
	verifier, _ := newVerifier(h)
	for name, token := range map[string]string{
		"RS256":                  h.token(nil),
		"ES256":                  sign(t, jwt.SigningMethodES256, "ec-1", h.ec, claims(nil)),
		"audience as text":       h.token(func(c jwt.MapClaims) { c["aud"] = audience }),
		"several audiences":      h.token(func(c jwt.MapClaims) { c["aud"] = []string{"other", audience} }),
		"scp list":               h.token(func(c jwt.MapClaims) { delete(c, "scope"); c["scp"] = []string{"tasks:read"} }),
		"expiry inside the skew": h.token(func(c jwt.MapClaims) { c["exp"] = start.Add(-10 * time.Second).Unix() }),
		"nbf inside the skew":    h.token(func(c jwt.MapClaims) { c["nbf"] = start.Add(10 * time.Second).Unix() }),
		"no nbf":                 h.token(func(c jwt.MapClaims) { delete(c, "nbf") }),
	} {
		principal, err := verifier.Verify(t.Context(), token)
		require.NoError(t, err, name)
		assert.Equal(t, "client-1", principal.ClientID, name)
	}
	principal, err := verifier.Verify(t.Context(), h.token(func(c jwt.MapClaims) {
		c["scope"] = "tasks:read"
		c["scp"] = []string{"tasks:write", "tasks:read"}
	}))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"tasks:read", "tasks:write"}, principal.Scopes)
	principal, err = verifier.Verify(t.Context(), h.token(func(c jwt.MapClaims) { delete(c, "scope") }))
	require.NoError(t, err)
	assert.Empty(t, principal.Scopes)
}

// AC-014-04
func TestVerifyRefusesBadTokens(t *testing.T) {
	h := newHydra(t)
	verifier, _ := newVerifier(h)
	otherRSA, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	good := h.token(nil)
	parts := strings.Split(good, ".")
	altered := parts[0] + "." + b64([]byte(`{"iss":"`+issuer+`","aud":["`+audience+`"],"client_id":"admin","exp":99999999999}`)) + "." + parts[2]
	none := b64([]byte(`{"alg":"none","typ":"JWT","kid":"rsa-1"}`)) + "." + parts[1] + "."
	publicPEM := h.rsa.N.Bytes()

	for name, token := range map[string]string{
		"empty":            "",
		"garbage":          "abc",
		"two parts":        parts[0] + "." + parts[1],
		"expired":          h.token(func(c jwt.MapClaims) { c["exp"] = start.Add(-time.Hour).Unix() }),
		"expired by skew":  h.token(func(c jwt.MapClaims) { c["exp"] = start.Add(-40 * time.Second).Unix() }),
		"no expiry":        h.token(func(c jwt.MapClaims) { delete(c, "exp") }),
		"not yet valid":    h.token(func(c jwt.MapClaims) { c["nbf"] = start.Add(time.Hour).Unix() }),
		"other key":        sign(t, jwt.SigningMethodRS256, "rsa-1", otherRSA, claims(nil)),
		"altered payload":  altered,
		"alg none":         none,
		"HMAC with a key":  sign(t, jwt.SigningMethodHS256, "rsa-1", publicPEM, claims(nil)),
		"other issuer":     h.token(func(c jwt.MapClaims) { c["iss"] = "https://evil.test" }),
		"no issuer":        h.token(func(c jwt.MapClaims) { delete(c, "iss") }),
		"other audience":   h.token(func(c jwt.MapClaims) { c["aud"] = []string{"other"} }),
		"no audience":      h.token(func(c jwt.MapClaims) { delete(c, "aud") }),
		"no client_id":     h.token(func(c jwt.MapClaims) { delete(c, "client_id") }),
		"empty client_id":  h.token(func(c jwt.MapClaims) { c["client_id"] = "" }),
		"client_id number": h.token(func(c jwt.MapClaims) { c["client_id"] = 7 }),
		"unknown kid":      sign(t, jwt.SigningMethodRS256, "nope", h.rsa, claims(nil)),
		"no kid":           sign(t, jwt.SigningMethodRS256, "", h.rsa, claims(nil)),
		"RSA key for ES":   sign(t, jwt.SigningMethodES256, "rsa-1", h.ec, claims(nil)),
	} {
		_, err := verifier.Verify(t.Context(), token)
		require.Error(t, err, name)
		assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err), name)
		assert.NotContains(t, err.Error(), token+"x", name)
	}
}

// AC-014-07
func TestKeyRotation(t *testing.T) {
	h := newHydra(t)
	verifier, clk := newVerifier(h)
	_, err := verifier.Verify(t.Context(), h.token(nil))
	require.NoError(t, err)
	assert.EqualValues(t, 1, h.hits.Load(), "the keys are read once and cached")
	_, err = verifier.Verify(t.Context(), h.token(nil))
	require.NoError(t, err)
	assert.EqualValues(t, 1, h.hits.Load())

	// Hydra rotates: the new key is served, the old one is gone.
	newKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	h.publish(map[string]any{"kid": "rsa-2", "key": &newKey.PublicKey})
	fresh := sign(t, jwt.SigningMethodRS256, "rsa-2", newKey, claims(nil))

	_, err = verifier.Verify(t.Context(), fresh)
	assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err), "the keys were read less than 10 s ago")
	assert.EqualValues(t, 1, h.hits.Load(), "an unknown key identifier cannot make the API call Hydra again and again")

	clk.advance(11 * time.Second)
	_, err = verifier.Verify(t.Context(), fresh)
	require.NoError(t, err)
	assert.EqualValues(t, 2, h.hits.Load())
	_, err = verifier.Verify(t.Context(), h.token(nil))
	assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err), "the old key is no longer served")
}

// AC-014-07
func TestKeysUnavailable(t *testing.T) {
	h := newHydra(t)
	good := h.token(nil)
	h.set(http.StatusInternalServerError, []byte("boom https://secret.example/jwks"))
	verifier, clk := newVerifier(h)

	_, err := verifier.Verify(t.Context(), good)
	require.Error(t, err)
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err), "no keys and Hydra does not answer: never a pass")
	assert.EqualValues(t, 1, h.hits.Load())
	_, err = verifier.Verify(t.Context(), good)
	assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err))
	assert.EqualValues(t, 1, h.hits.Load(), "a failed read is not repeated within 10 s")

	h.publish(map[string]any{"kid": "rsa-1", "key": &h.rsa.PublicKey})
	clk.advance(11 * time.Second)
	_, err = verifier.Verify(t.Context(), good)
	require.NoError(t, err, "Hydra is back")

	// With keys cached, Hydra going away changes nothing for known keys.
	h.set(http.StatusInternalServerError, nil)
	clk.advance(time.Minute)
	_, err = verifier.Verify(t.Context(), good)
	require.NoError(t, err)
	_, err = verifier.Verify(t.Context(), sign(t, jwt.SigningMethodRS256, "nope", h.rsa, claims(nil)))
	assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err))
}

// AC-014-07, AC-014-09
func TestBadKeySets(t *testing.T) {
	for name, tt := range map[string]struct {
		status int
		body   string
	}{
		"not json":   {200, "<html>"},
		"not found":  {404, `{"keys":[]}`},
		"too large":  {200, `{"keys":[],"padding":"` + strings.Repeat("a", 2<<20) + `"}`},
		"wrong type": {200, `{"keys":"x"}`},
	} {
		h := newHydra(t)
		h.set(tt.status, []byte(tt.body))
		verifier, _ := newVerifier(h)
		_, err := verifier.Verify(t.Context(), h.token(nil))
		assert.Equal(t, kernel.KindUnavailable, kernel.KindOf(err), name)
		assert.NotContains(t, err.Error(), "secret", name)
	}

	// Keys that are not usable are skipped; the usable ones work.
	h := newHydra(t)
	good, err := json.Marshal(map[string]any{"keys": []map[string]any{
		{"kty": "oct", "kid": "rsa-1", "k": "AAAA"},
		{"kty": "RSA", "kid": "short", "n": "!!", "e": "AQAB"},
		{"kty": "EC", "kid": "p384", "crv": "P-384", "x": "AA", "y": "AA"},
		{"kty": "RSA", "kid": "enc", "use": "enc", "n": b64(h.rsa.N.Bytes()), "e": "AQAB"},
		{"kty": "RSA", "kid": "rsa-1", "use": "sig", "n": b64(h.rsa.N.Bytes()), "e": "AQAB"},
	}})
	require.NoError(t, err)
	h.set(200, good)
	verifier, _ := newVerifier(h)
	_, err = verifier.Verify(t.Context(), h.token(nil))
	require.NoError(t, err)
	_, err = verifier.Verify(t.Context(), sign(t, jwt.SigningMethodRS256, "enc", h.rsa, claims(nil)))
	assert.Equal(t, kernel.KindUnauthenticated, kernel.KindOf(err), "a key for encryption does not verify")
}

// AC-040-09: the subject and the role of a user token are read.
func TestAC_040_09_UserClaims(t *testing.T) {
	h := newHydra(t)
	verifier, _ := newVerifier(h)
	principal, err := verifier.Verify(t.Context(), h.token(func(c jwt.MapClaims) { c["sub"], c["role"] = "user-id", "admin" }))
	require.NoError(t, err)
	assert.Equal(t, "user-id", principal.Subject)
	assert.Equal(t, domain.RoleAdmin, principal.Role)
	assert.Equal(t, "user-id", principal.ClientID, "AC-041-12: the client of a user is the user")
	principal, err = verifier.Verify(t.Context(), h.token(nil))
	require.NoError(t, err)
	assert.Empty(t, principal.Role)
}
