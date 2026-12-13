package postgres

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// lockKey is the key of the advisory lock of the cron leader: "AIONCRON".
const lockKey int64 = 0x41494F4E43524F4E

// closeWait bounds how long giving the lock up may take.
const closeWait = 2 * time.Second

// Lock is the leader lock: a PostgreSQL advisory lock that lives as long as the connection that holds
// it. If the connection breaks, PostgreSQL frees the lock and another scheduler can take it (ADR-0116).
type Lock struct {
	pool *pgxpool.Pool
	mu   sync.Mutex
	conn *pgxpool.Conn
}

// NewLock returns a lock on the pool.
func NewLock(pool *pgxpool.Pool) *Lock { return &Lock{pool: pool} }

// Acquire takes the lock if it is free, or checks that the connection that holds it is alive.
func (l *Lock) Acquire(ctx context.Context) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn != nil {
		if _, err := l.conn.Exec(ctx, "select 1"); err != nil {
			l.drop()
			return false, fmt.Errorf("the connection of the lock is lost: %w", err)
		}
		return true, nil
	}
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return false, fmt.Errorf("take a connection for the lock: %w", err)
	}
	var held bool
	if err := conn.QueryRow(ctx, "select pg_try_advisory_lock($1)", lockKey).Scan(&held); err != nil {
		destroy(conn)
		return false, fmt.Errorf("try the advisory lock: %w", err)
	}
	if !held {
		conn.Release()
		return false, nil
	}
	l.conn = conn
	return true, nil
}

// Release gives the lock up. It is safe to call without holding it.
func (l *Lock) Release(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		return nil
	}
	conn := l.conn
	l.conn = nil
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeWait)
	defer cancel()
	var unlocked bool
	if err := conn.QueryRow(ctx, "select pg_advisory_unlock($1)", lockKey).Scan(&unlocked); err != nil || !unlocked {
		// Closing the connection frees the lock as well.
		destroy(conn)
		if err != nil {
			return fmt.Errorf("release the advisory lock: %w", err)
		}
		return nil
	}
	conn.Release()
	return nil
}

// drop closes the connection of the lock, which frees it in the database.
func (l *Lock) drop() {
	destroy(l.conn)
	l.conn = nil
}

// destroy closes a connection instead of giving it back to the pool.
func destroy(conn *pgxpool.Conn) {
	raw := conn.Hijack()
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	_ = raw.Close(ctx)
}
