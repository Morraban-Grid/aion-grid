// Package postgres checks the PostgreSQL dependency.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Checker is the health check of PostgreSQL.
type Checker struct{ pool *pgxpool.Pool }

// NewChecker returns a checker that uses the pool.
func NewChecker(pool *pgxpool.Pool) Checker { return Checker{pool: pool} }

// Name of the check.
func (Checker) Name() string { return "postgres" }

// Check pings the database.
func (c Checker) Check(ctx context.Context) error { return c.pool.Ping(ctx) }
