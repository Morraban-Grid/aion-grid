package kernel

import (
	"encoding/base64"
	"strings"
	"time"
	"uuid"
)

// The page sizes of lists (ADR-0082).
const (
	defaultPageLimit = 50
	maxPageLimit     = 200
)

// PageLimit returns the size of a page: the requested one, or 50 when none is requested.
func PageLimit(requested *int) (int, error) {
	if requested == nil {
		return defaultPageLimit, nil
	}
	if *requested < 1 || *requested > maxPageLimit {
		return 0, InvalidInput("Invalid page.", FieldError{Field: "limit", Message: "expected a number from 1 to 200"})
	}
	return *requested, nil
}

// EncodeCursor returns the opaque cursor that points after the item with this time and ID.
func EncodeCursor(createdAt time.Time, id ID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(createdAt.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

// DecodeCursor reads a cursor made by EncodeCursor.
func DecodeCursor(cursor string) (time.Time, ID, error) {
	invalid := InvalidInput("Invalid page.", FieldError{Field: "cursor", Message: "not a cursor of this list"})
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, ID{}, invalid
	}
	when, id, found := strings.Cut(string(data), "|")
	if !found {
		return time.Time{}, ID{}, invalid
	}
	createdAt, err := time.Parse(time.RFC3339Nano, when)
	if err != nil {
		return time.Time{}, ID{}, invalid
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return time.Time{}, ID{}, invalid
	}
	return createdAt.UTC(), parsed, nil
}
