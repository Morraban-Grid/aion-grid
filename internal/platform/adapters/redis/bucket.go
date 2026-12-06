package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/Morraban-Grid/aion-grid/internal/platform/domain"
)

// take is the whole token bucket in one script, so that no other call can come between the read
// and the write. It uses the clock of Redis, which every replica of the API shares.
// ARGV: rate per second, burst. It returns allowed (0 or 1), whole tokens left, and the
// milliseconds until one token is available and until the bucket is full.
var take = goredis.NewScript(`
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local time = redis.call('TIME')
local now = time[1] * 1000 + math.floor(time[2] / 1000)
local state = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(state[1])
local since = tonumber(state[2])
if tokens == nil or since == nil then
  tokens = burst
  since = now
end
tokens = math.min(burst, tokens + math.max(0, now - since) * rate / 1000)
local allowed = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
end
redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', now)
redis.call('PEXPIRE', KEYS[1], math.ceil(burst * 1000 / rate) + 1000)
local retry = 0
if allowed == 0 then
  retry = math.ceil((1 - tokens) * 1000 / rate)
end
return {allowed, math.floor(tokens), retry, math.ceil((burst - tokens) * 1000 / rate)}
`)

// TokenBucket keeps the buckets of the clients in Redis.
type TokenBucket struct{ client *goredis.Client }

// NewTokenBucket returns buckets that use the client.
func NewTokenBucket(client *goredis.Client) *TokenBucket { return &TokenBucket{client: client} }

// Take removes one token from the bucket of key.
func (b *TokenBucket) Take(ctx context.Context, key string, limit domain.Limit) (domain.Decision, error) {
	values, err := take.Run(ctx, b.client, []string{key}, limit.Rate, limit.Burst).Int64Slice()
	if err != nil {
		return domain.Decision{}, fmt.Errorf("take a token: %w", err)
	}
	if len(values) != 4 {
		return domain.Decision{}, errors.New("take a token: unexpected answer of the script")
	}
	return domain.Decision{
		Allowed:    values[0] == 1,
		Limit:      limit.Burst,
		Remaining:  int(values[1]),
		RetryAfter: time.Duration(values[2]) * time.Millisecond,
		Reset:      time.Duration(values[3]) * time.Millisecond,
	}, nil
}
