package main

import (
	"io"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AC-013-09
func TestAC_013_09_DatabaseDown(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	id := uuid.NewV7().String()
	client := http.Client{Timeout: 30 * time.Second}
	for _, path := range []string{"/api/v1/tasks", "/api/v1/tasks/" + id, "/api/v1/tasks/" + id + "/executions"} {
		response, err := client.Get(base + path)
		require.NoError(t, err)
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		assert.Equal(t, 500, response.StatusCode, path)
		assert.Contains(t, string(body), "urn:aion:problem:internal", path)
		for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
			assert.NotContains(t, string(body), secret, path)
		}
	}
}
