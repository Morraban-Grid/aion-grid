package domain

import (
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// Entry is one line of the append-only audit log (section 6.1).
type Entry struct {
	ID        kernel.ID
	Entity    string
	EntityID  string
	Action    string
	FromState string // empty when the entity did not exist
	ToState   string
	Actor     string
	Reason    string
	At        time.Time
}

// Filter chooses audit entries. A nil field is not applied; the times are inclusive.
type Filter struct {
	Entity   *string
	EntityID *string
	Action   *string
	Actor    *string
	From     *time.Time
	To       *time.Time
}
