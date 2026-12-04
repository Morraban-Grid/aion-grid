//go:build integration

package main

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/modules/redis"
)

// readyz starts a role with the given settings and returns the answer of its readiness endpoint.
func readyz(t *testing.T, role string, values map[string]string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderr syncBuffer
	code := make(chan int, 1)
	go func() { code <- run(ctx, []string{role}, lookup(values), &stdout, &stderr) }()
	defer func() {
		cancel()
		assert.Equal(t, 0, <-code, stderr.String())
	}()

	client := http.Client{Timeout: 10 * time.Second}
	response, err := client.Get("http://" + address(t, &stdout) + "/readyz")
	require.NoError(t, err)
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body)
}

// AC-007-04
func TestAC_007_04_ReadyWithRealDependencies(t *testing.T) {
	ctx := context.Background()
	database, err := postgres.Run(ctx, "postgres:18.7-alpine", postgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, database)
	require.NoError(t, err)
	broker, err := redis.Run(ctx, "redis:8.12.0-alpine")
	testcontainers.CleanupContainer(t, broker)
	require.NoError(t, err)

	databaseURL, err := database.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	redisURL, err := broker.ConnectionString(ctx)
	require.NoError(t, err)

	for _, role := range roles {
		status, body := readyz(t, role, settings(map[string]string{
			"AION_DATABASE_URL": databaseURL, "AION_REDIS_URL": redisURL,
		}))
		assert.Equal(t, http.StatusOK, status, role)
		assert.JSONEq(t, `{"status":"ok","checks":{"postgres":"ok","redis":"ok"}}`, body, role)
	}
}

// AC-007-05
func TestAC_007_05_UnreachableDependencies(t *testing.T) {
	started := time.Now()
	status, body := readyz(t, "api", settings(nil))
	assert.Less(t, time.Since(started), 8*time.Second)
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.JSONEq(t, `{"status":"unavailable","checks":{"postgres":"unreachable","redis":"unreachable"}}`, body)
}
