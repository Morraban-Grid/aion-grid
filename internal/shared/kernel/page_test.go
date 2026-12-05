package kernel_test

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

// AC-009-07
func TestAC_009_07_CursorRoundTrip(t *testing.T) {
	id := kernel.UUIDv7Generator{}.NewID()
	created := time.Date(2026, 12, 5, 10, 30, 0, 123456789, time.FixedZone("UTC-5", -5*3600))

	cursor := kernel.EncodeCursor(created, id)
	assert.Regexp(t, `^[A-Za-z0-9_-]+$`, cursor, "safe in a query string")
	gotTime, gotID, err := kernel.DecodeCursor(cursor)

	require.NoError(t, err)
	assert.True(t, created.Equal(gotTime))
	assert.Equal(t, time.UTC, gotTime.Location())
	assert.Equal(t, id, gotID)
}

// AC-009-08
func TestAC_009_08_InvalidPage(t *testing.T) {
	encode := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }
	for _, cursor := range []string{
		"", "%%%", encode("no separator"), encode("yesterday|" + kernel.UUIDv7Generator{}.NewID().String()),
		encode("2026-12-05T10:30:00Z|not-an-id"),
	} {
		_, _, err := kernel.DecodeCursor(cursor)
		assertInvalidField(t, err, "cursor")
	}

	limit, err := kernel.PageLimit(nil)
	require.NoError(t, err)
	assert.Equal(t, 50, limit)
	for _, valid := range []int{1, 200} {
		limit, err = kernel.PageLimit(&valid)
		require.NoError(t, err)
		assert.Equal(t, valid, limit)
	}
	for _, invalid := range []int{-1, 0, 201} {
		_, err = kernel.PageLimit(&invalid)
		assertInvalidField(t, err, "limit")
	}
}

func assertInvalidField(t *testing.T, err error, field string) {
	t.Helper()
	var target *kernel.Error
	require.ErrorAs(t, err, &target)
	assert.Equal(t, kernel.KindInvalidInput, target.Kind)
	require.Len(t, target.Fields, 1)
	assert.Equal(t, field, target.Fields[0].Field)
}
