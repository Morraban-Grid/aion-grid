package kernel

import "uuid"

// ID identifies an entity. New IDs are UUIDv7, so they sort by creation time.
type ID = uuid.UUID

// IDGenerator creates new IDs.
type IDGenerator interface {
	NewID() ID
}

// UUIDv7Generator generates UUIDv7 identifiers.
type UUIDv7Generator struct{}

// NewID returns a new UUIDv7.
func (UUIDv7Generator) NewID() ID { return uuid.NewV7() }
