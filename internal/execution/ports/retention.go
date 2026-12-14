package ports

import (
	"context"
	"time"
)

// Retention deletes what is old (ADR-0118). Each method deletes up to limit rows in one transaction and
// returns how many it deleted.
type Retention interface {
	// DeleteEndedTasks deletes tasks that ended and have not changed since before, with what belongs to them.
	DeleteEndedTasks(ctx context.Context, before time.Time, limit int) (int, error)
	// DeleteAuditEntries deletes audit entries older than before.
	DeleteAuditEntries(ctx context.Context, before time.Time, limit int) (int, error)
	// DeletePublishedEvents deletes outbox events that were published before the time.
	DeletePublishedEvents(ctx context.Context, before time.Time, limit int) (int, error)
	// DeleteExpiredKeys deletes idempotency keys that expired before now.
	DeleteExpiredKeys(ctx context.Context, now time.Time, limit int) (int, error)
}
