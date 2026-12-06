//go:build integration

package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/redis"
)

const typesPath = "/api/v1/task-types"

func emptyRedis(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	container, err := redis.Run(ctx, "redis:8.12.0-alpine")
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(ctx)
	require.NoError(t, err)
	return url
}

// limitedAPI runs the api role with a real Redis and the given limit ("rate:burst").
func limitedAPI(t *testing.T, limit string) (string, *syncBuffer) {
	t.Helper()
	return startAPI(t, settings(map[string]string{"AION_REDIS_URL": emptyRedis(t), "AION_RATE_LIMIT_CLIENT": limit}))
}

func bearer(t *testing.T, client string) string {
	t.Helper()
	return "Bearer " + tokenWith(t, client, "tasks:read tasks:write", nil)
}

func number(t *testing.T, headers http.Header, name string) int {
	t.Helper()
	value, err := strconv.Atoi(headers.Get(name))
	require.NoError(t, err, "%s: %q", name, headers.Get(name))
	return value
}

// AC-015-01
func TestAC_015_01_Headers(t *testing.T) {
	base, _ := limitedAPI(t, "1:9")
	status, body, headers := getAs(t, base, typesPath, bearer(t, "client-a"))
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, 9, number(t, headers, "RateLimit-Limit"))
	assert.Equal(t, 8, number(t, headers, "RateLimit-Remaining"))
	assert.Positive(t, number(t, headers, "RateLimit-Reset"))

	_, _, headers = getAs(t, base, typesPath, bearer(t, "client-a"))
	assert.Equal(t, 7, number(t, headers, "RateLimit-Remaining"))
}

// AC-015-02
func TestAC_015_02_OverTheLimit(t *testing.T) {
	url := emptyDatabase(t)
	runMigrate(t, url, "up")
	base, _ := startAPI(t, settings(map[string]string{
		"AION_DATABASE_URL": url, "AION_REDIS_URL": emptyRedis(t), "AION_RATE_LIMIT_CLIENT": "1:1",
	}))
	status, body := submit(t, base, chaosTask, "key-1")
	require.Equal(t, http.StatusAccepted, status, body)

	status, body = submit(t, base, chaosTask, "key-2")
	assert.Equal(t, http.StatusTooManyRequests, status, body)
	assert.Contains(t, body, "urn:aion:problem:rate_limited")
	_, _, headers := getAs(t, base, typesPath, bearer(t, testClient))
	assert.GreaterOrEqual(t, number(t, headers, "Retry-After"), 1)
	assert.Equal(t, 0, number(t, headers, "RateLimit-Remaining"))

	pool := openPool(t, url)
	for _, table := range []string{"tasks", "outbox_events", "audit_log", "idempotency_keys"} {
		assert.Equal(t, 1, count(t, pool, table), table)
	}
}

// AC-015-03
func TestAC_015_03_Refill(t *testing.T) {
	base, _ := limitedAPI(t, "2:2")
	token := bearer(t, "client-a")
	for range 2 {
		status, _, _ := getAs(t, base, typesPath, token)
		require.Equal(t, http.StatusOK, status)
	}
	status, _, headers := getAs(t, base, typesPath, token)
	require.Equal(t, http.StatusTooManyRequests, status)
	time.Sleep(time.Duration(number(t, headers, "Retry-After")) * time.Second)
	status, _, _ = getAs(t, base, typesPath, token)
	assert.Equal(t, http.StatusOK, status, "accepted once the time of Retry-After has passed")

	time.Sleep(2500 * time.Millisecond) // longer than a full refill
	for range 2 {
		status, _, _ = getAs(t, base, typesPath, token)
		assert.Equal(t, http.StatusOK, status)
	}
	status, _, _ = getAs(t, base, typesPath, token)
	assert.Equal(t, http.StatusTooManyRequests, status, "never more than the burst")
}

// AC-015-04
func TestAC_015_04_ClientsAreSeparate(t *testing.T) {
	base, _ := limitedAPI(t, "1:1")
	status, _, _ := getAs(t, base, typesPath, bearer(t, "client-a"))
	require.Equal(t, http.StatusOK, status)
	status, _, _ = getAs(t, base, typesPath, bearer(t, "client-a"))
	require.Equal(t, http.StatusTooManyRequests, status)
	status, _, _ = getAs(t, base, typesPath, bearer(t, "client-b"))
	assert.Equal(t, http.StatusOK, status)
}

// AC-015-05
func TestAC_015_05_SharedBetweenInstances(t *testing.T) {
	values := settings(map[string]string{"AION_REDIS_URL": emptyRedis(t), "AION_RATE_LIMIT_CLIENT": "1:2"})
	first, _ := startAPI(t, values)
	second, _ := startAPI(t, values)
	token := bearer(t, "client-a")
	for _, base := range []string{first, second} {
		status, _, _ := getAs(t, base, typesPath, token)
		require.Equal(t, http.StatusOK, status)
	}
	for _, base := range []string{first, second} {
		status, _, _ := getAs(t, base, typesPath, token)
		assert.Equal(t, http.StatusTooManyRequests, status)
	}
}

// AC-015-07
func TestAC_015_07_NoTokensForRefusedRequests(t *testing.T) {
	base, _ := limitedAPI(t, "1:1")
	expired := tokenWith(t, "client-a", "tasks:read", func(claims jwt.MapClaims) {
		claims["exp"] = time.Now().Add(-time.Hour).Unix()
	})
	for range 3 {
		status, _, headers := getAs(t, base, typesPath, "")
		assert.Equal(t, http.StatusUnauthorized, status)
		assert.Empty(t, headers.Get("RateLimit-Limit"))
		status, _, _ = getAs(t, base, typesPath, "Bearer "+expired)
		assert.Equal(t, http.StatusUnauthorized, status)
		status, _ = submitAs(t, base, "Bearer "+tokenWith(t, "client-a", "tasks:read", nil), chaosTask, "key")
		assert.Equal(t, http.StatusForbidden, status)
	}
	for _, path := range []string{"/healthz", "/readyz", "/healthz", "/healthz"} {
		status, _, headers := getAs(t, base, path, "")
		assert.NotEqual(t, http.StatusTooManyRequests, status, path)
		assert.Empty(t, headers.Get("RateLimit-Limit"), path)
	}
	status, body, _ := getAs(t, base, typesPath, bearer(t, "client-a"))
	assert.Equal(t, http.StatusOK, status, "its only token was still there: %s", body)
}

// AC-015-08
func TestAC_015_08_BeforeTheBody(t *testing.T) {
	base, _ := limitedAPI(t, "1:1")
	status, _, _ := getAs(t, base, typesPath, bearer(t, "client-a"))
	require.Equal(t, http.StatusOK, status)

	token := bearer(t, "client-a")
	for name, body := range map[string]string{
		"too large": strings.Repeat("x", 1<<20),
		"not json":  "{not json",
	} {
		status, answer := submitAs(t, base, token, body, "key")
		assert.Equal(t, http.StatusTooManyRequests, status, "%s: %s", name, answer)
	}
}

// AC-015-09
func TestAC_015_09_Settings(t *testing.T) {
	base, _ := limitedAPI(t, "5:9")
	_, _, headers := getAs(t, base, typesPath, bearer(t, "client-a"))
	assert.Equal(t, 9, number(t, headers, "RateLimit-Limit"))
}

func openPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}
