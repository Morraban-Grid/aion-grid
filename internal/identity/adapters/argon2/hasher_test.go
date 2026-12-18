package argon2adapter_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	argon2adapter "github.com/Morraban-Grid/aion-grid/internal/identity/adapters/argon2"
)

// AC-040-02
func TestAC_040_02_Argon2id(t *testing.T) {
	hasher := argon2adapter.New()
	ctx := context.Background()
	first, err := hasher.Hash(ctx, "a long passphrase ñ")
	require.NoError(t, err)
	second, err := hasher.Hash(ctx, "a long passphrase ñ")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(first, "$argon2id$v=19$m=65536,t=3,p=2$"), first)
	assert.NotEqual(t, first, second, "a new salt each time")
	assert.NotContains(t, first, "passphrase")
	parts := strings.Split(first, "$")
	require.Len(t, parts, 6)
	assert.Len(t, parts[4], 22, "16 bytes of salt")
	assert.Len(t, parts[5], 43, "32 bytes of key")

	for password, want := range map[string]bool{"a long passphrase ñ": true, "a long passphrase n": false, "": false} {
		ok, err := hasher.Verify(ctx, first, password)
		require.NoError(t, err)
		assert.Equal(t, want, ok, password)
	}
	for _, bad := range []string{
		"", "plain", "$argon2i$" + strings.Join(parts[2:], "$"), strings.Replace(first, "v=19", "v=16", 1),
		strings.Replace(first, "m=65536", "m=4194304", 1), strings.Replace(first, "t=3", "t=0", 1),
		strings.Replace(first, "p=2", "p=0", 1), strings.Replace(first, "t=3", "t=3,x=1", 1),
		"$argon2id$v=19$m=65536,t=3,p=2$!!$" + parts[5], "$argon2id$v=19$m=65536,t=3,p=2$" + parts[4] + "$AAAA",
	} {
		ok, err := hasher.Verify(ctx, bad, "a long passphrase ñ")
		assert.Error(t, err, bad)
		assert.False(t, ok)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = hasher.Hash(canceled, "x")
	assert.ErrorIs(t, err, context.Canceled)
	_, err = hasher.Verify(canceled, first, "x")
	assert.ErrorIs(t, err, context.Canceled)
}
