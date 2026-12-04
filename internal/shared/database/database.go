package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// The parse errors of the drivers are replaced, because they can repeat parts of the URL.

// NewPostgres returns a pool that connects when it is first used.
func NewPostgres(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, errors.New("AION_DATABASE_URL: expected a postgres:// URL")
	}
	return pool, nil
}

// NewRedis returns a client that connects when it is first used.
func NewRedis(url string) (*redis.Client, error) {
	options, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("AION_REDIS_URL: expected a redis:// URL")
	}
	return redis.NewClient(options), nil
}
