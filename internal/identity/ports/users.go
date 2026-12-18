package ports

import (
	"context"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// UserRepository stores the dashboard users.
type UserRepository interface {
	// Insert stores a new user. A repeated email, in any case, is a conflict.
	Insert(ctx context.Context, user domain.User) error
	// ByID returns a user, or a not found error.
	ByID(ctx context.Context, id kernel.ID) (domain.User, error)
	// ByEmail returns the user with the email in any case, or a not found error.
	ByEmail(ctx context.Context, email string) (domain.User, error)
	// List returns users newest first, those older than after when it is set.
	List(ctx context.Context, after *kernel.ID, limit int) ([]domain.User, error)
	// LockActiveAdmins returns the active admins and locks their rows until the transaction ends.
	LockActiveAdmins(ctx context.Context) ([]kernel.ID, error)
	// Update stores the role, the active flag and the time of the change.
	Update(ctx context.Context, user domain.User) error
}

// PasswordHasher hashes passwords slowly (ADR-0137).
type PasswordHasher interface {
	Hash(ctx context.Context, password string) (string, error)
	Verify(ctx context.Context, hash, password string) (bool, error)
}

// Transactor runs fn in one transaction.
type Transactor interface {
	WithinTransaction(ctx context.Context, fn func(context.Context) error) error
}

// AuditEntry is a change of a user. The composition root writes it to the audit log, because the
// audit module imports this one.
type AuditEntry struct {
	UserID   string
	Action   string
	From, To string
	Actor    string
}

// AuditRecorder records the changes of the users, in the transaction of the change.
type AuditRecorder interface {
	Record(ctx context.Context, entry AuditEntry) error
}
