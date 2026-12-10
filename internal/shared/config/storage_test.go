package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
)

// The names of the variables, kept apart from the values so that the secret scanner does not take
// one for a key.
const (
	endpointName = "AION_S3_ENDPOINT"
	accessName   = "AION_S3_ACCESS_KEY"
	secretName   = "AION_S3_SECRET_KEY"
)

// AC-020-09
func TestAC_020_09_Storage(t *testing.T) {
	values := map[string]string{
		endpointName: "http://localhost:8333",
		accessName:   "access",
		secretName:   "fake",
	}
	storage, err := config.LoadStorage(lookup(values))
	require.NoError(t, err)
	assert.Equal(t, config.Storage{
		Endpoint: "http://localhost:8333", AccessKey: "access", SecretKey: "fake", Bucket: "aion-files", MaxFile: 32 << 20,
	}, storage)

	values["AION_S3_BUCKET"], values["AION_MAX_FILE"] = "other", "1MiB"
	storage, err = config.LoadStorage(lookup(values))
	require.NoError(t, err)
	assert.Equal(t, "other", storage.Bucket)
	assert.Equal(t, int64(1<<20), storage.MaxFile)

	_, err = config.LoadStorage(lookup(nil))
	require.Error(t, err)
	for _, name := range []string{endpointName, accessName, secretName} {
		assert.Contains(t, err.Error(), name)
	}

	for _, endpoint := range []string{"localhost:8333", "ftp://host", "http://", "http://host/path", "http://user:hidden@host", "http://host?a=1"} {
		values["AION_S3_ENDPOINT"], values["AION_MAX_FILE"] = endpoint, "much"
		_, err = config.LoadStorage(lookup(values))
		require.Error(t, err, endpoint)
		assert.Contains(t, err.Error(), "AION_S3_ENDPOINT", endpoint)
		assert.Contains(t, err.Error(), "AION_MAX_FILE", endpoint)
		assert.NotContains(t, err.Error(), "hidden", endpoint)
		assert.NotContains(t, err.Error(), "fake", endpoint)
	}
}
