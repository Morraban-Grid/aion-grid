//go:build integration

package redisadapter_test

import (
	"context"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/redis"

	redisadapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/redis"
)

// AC-041-06
func TestAC_041_06_FiveAttemptsInAMinute(t *testing.T) {
	ctx := context.Background()
	container, err := redis.Run(ctx, "redis:8.12.0-alpine")
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(ctx)
	require.NoError(t, err)
	options, err := goredis.ParseURL(url)
	require.NoError(t, err)
	client := goredis.NewClient(options)
	t.Cleanup(func() { _ = client.Close() })
	limiter := redisadapter.NewLoginLimiter(client)

	for range 5 {
		allowed, _, err := limiter.Allow(ctx, "a")
		require.NoError(t, err)
		assert.True(t, allowed)
	}
	allowed, retry, err := limiter.Allow(ctx, "a")
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.Greater(t, retry, 50*time.Second)
	assert.LessOrEqual(t, retry, time.Minute)
	allowed, _, err = limiter.Allow(ctx, "b")
	require.NoError(t, err)
	assert.True(t, allowed, "each key counts apart")
	assert.EqualValues(t, 5, client.ZCard(ctx, "aion:login:a").Val(), "a refused attempt is not counted")

	require.NoError(t, client.Close())
	_, _, err = limiter.Allow(ctx, "a")
	assert.Error(t, err)
}
