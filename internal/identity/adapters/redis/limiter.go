// Package redisadapter counts the attempts of the logins in Redis.
package redisadapter

import (
	"context"
	"fmt"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/Morraban-Grid/aion-grid/internal/identity/ports"
)

const (
	prefix   = "aion:login:"
	attempts = 5
	window   = time.Minute
	timeout  = 500 * time.Millisecond
)

// allow keeps the times of the attempts of the last window in a sorted set, in one script, with the
// clock of Redis. A refused attempt is not added. ARGV: window in ms, attempts, name of this one.
// It returns 0 when the attempt is allowed, or the milliseconds until one is.
var allow = goredis.NewScript(`
local window = tonumber(ARGV[1])
local time = redis.call('TIME')
local now = time[1] * 1000 + math.floor(time[2] / 1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - window)
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[2]) then
  local oldest = redis.call('ZRANGE', KEYS[1], 0, 0, 'WITHSCORES')
  return math.max(1, tonumber(oldest[2]) + window - now)
end
redis.call('ZADD', KEYS[1], now, ARGV[3])
redis.call('PEXPIRE', KEYS[1], window)
return 0
`)

// LoginLimiter allows 5 attempts in any minute for each key (FR-046).
type LoginLimiter struct{ client goredis.Scripter }

var _ ports.LoginLimiter = (*LoginLimiter)(nil)

// NewLoginLimiter returns the limiter.
func NewLoginLimiter(client goredis.Scripter) *LoginLimiter { return &LoginLimiter{client: client} }

// Allow counts one attempt of the key, or says how long to wait.
func (l *LoginLimiter) Allow(ctx context.Context, key string) (bool, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	wait, err := allow.Run(ctx, l.client, []string{prefix + key}, window.Milliseconds(), attempts, uuid.NewV7().String()).Int64()
	if err != nil {
		return false, 0, fmt.Errorf("count login attempts: %w", err)
	}
	return wait == 0, time.Duration(wait) * time.Millisecond, nil
}
