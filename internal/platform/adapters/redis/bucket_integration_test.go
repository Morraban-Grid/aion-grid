//go:build integration

package redis_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/redis"

	redisadapter "github.com/Morraban-Grid/aion-grid/internal/platform/adapters/redis"
	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

func newClient(t *testing.T) *goredis.Client {
	t.Helper()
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
	return client
}

func take(t *testing.T, bucket *redisadapter.TokenBucket, key string, limit domain.Limit) domain.Decision {
	t.Helper()
	decision, err := bucket.Take(context.Background(), key, limit)
	require.NoError(t, err)
	return decision
}

// AC-015-01, AC-015-02
func TestTheBurstIsAllowedAndThenRefused(t *testing.T) {
	bucket := redisadapter.NewTokenBucket(newClient(t))
	limit := domain.Limit{Rate: 10, Burst: 3}

	for _, remaining := range []int{2, 1, 0} {
		decision := take(t, bucket, "aion:ratelimit:a", limit)
		assert.True(t, decision.Allowed)
		assert.Equal(t, 3, decision.Limit)
		assert.Equal(t, remaining, decision.Remaining)
		assert.Positive(t, decision.Reset)
	}
	decision := take(t, bucket, "aion:ratelimit:a", limit)
	assert.False(t, decision.Allowed)
	assert.Equal(t, 0, decision.Remaining)
	assert.Positive(t, decision.RetryAfter)
	assert.LessOrEqual(t, decision.RetryAfter, 100*time.Millisecond, "one token every 100 ms")
	assert.Greater(t, decision.Reset, decision.RetryAfter)
}

// AC-015-03
func TestTheBucketRefillsAtTheRateAndNeverBeyondTheBurst(t *testing.T) {
	bucket := redisadapter.NewTokenBucket(newClient(t))
	limit := domain.Limit{Rate: 20, Burst: 2}
	for range 2 {
		require.True(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed)
	}
	require.False(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed)

	time.Sleep(70 * time.Millisecond) // one token at 20 per second is 50 ms
	assert.True(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed)
	assert.False(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed, "only one token came back")

	time.Sleep(400 * time.Millisecond) // far more than a full bucket
	assert.True(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed)
	assert.True(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed)
	assert.False(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed, "never more than the burst")
}

// AC-015-04
func TestEachKeyHasItsOwnBucket(t *testing.T) {
	bucket := redisadapter.NewTokenBucket(newClient(t))
	limit := domain.Limit{Rate: 1, Burst: 1}
	require.True(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed)
	assert.False(t, take(t, bucket, "aion:ratelimit:a", limit).Allowed)
	assert.True(t, take(t, bucket, "aion:ratelimit:b", limit).Allowed)
}

// AC-015-05: replicas share one bucket, and a burst of calls at once cannot take more than it holds.
func TestConcurrentCallsNeverTakeMoreThanTheBurst(t *testing.T) {
	client := newClient(t)
	limit := domain.Limit{Rate: 1, Burst: 10}
	var allowed atomic.Int32
	var group sync.WaitGroup
	for i := range 100 {
		group.Add(1)
		go func() {
			defer group.Done()
			bucket := redisadapter.NewTokenBucket(client) // as if from another replica
			if take(t, bucket, "aion:ratelimit:a", limit).Allowed {
				allowed.Add(1)
			}
			_ = i
		}()
	}
	group.Wait()
	assert.GreaterOrEqual(t, allowed.Load(), int32(10))
	assert.LessOrEqual(t, allowed.Load(), int32(11), "at 1 token per second, one may come back during the test")
}

// An idle client leaves nothing behind.
func TestTheKeyExpires(t *testing.T) {
	client := newClient(t)
	bucket := redisadapter.NewTokenBucket(client)
	take(t, bucket, "aion:ratelimit:a", domain.Limit{Rate: 100, Burst: 2})

	ttl, err := client.PTTL(context.Background(), "aion:ratelimit:a").Result()
	require.NoError(t, err)
	assert.Positive(t, ttl)
	assert.LessOrEqual(t, ttl, 1100*time.Millisecond, "a full refill takes 20 ms, and one second more")

	assert.Eventually(t, func() bool {
		n, err := client.Exists(context.Background(), "aion:ratelimit:a").Result()
		return err == nil && n == 0
	}, 3*time.Second, 50*time.Millisecond)
}

// AC-015-06
func TestAnUnreachableRedisIsAnError(t *testing.T) {
	client := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	_, err := redisadapter.NewTokenBucket(client).Take(context.Background(), "aion:ratelimit:a",
		domain.Limit{Rate: 1, Burst: 1})
	assert.Error(t, err)
}
