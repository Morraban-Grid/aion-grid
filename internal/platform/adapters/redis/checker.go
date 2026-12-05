// Package redis checks the Redis dependency.
package redis

import (
	"context"

	goredis "github.com/redis/go-redis/v9"
)

// Checker is the health check of Redis.
type Checker struct{ client *goredis.Client }

// NewChecker returns a checker that uses the client.
func NewChecker(client *goredis.Client) Checker { return Checker{client: client} }

// Name of the check.
func (Checker) Name() string { return "redis" }

// Check sends PING.
func (c Checker) Check(ctx context.Context) error { return c.client.Ping(ctx).Err() }
