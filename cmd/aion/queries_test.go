package main

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
)

// AC-013-09
func TestAC_013_09_DatabaseDown(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	id := uuid.NewV7().String()
	for _, path := range []string{"/api/v1/tasks", "/api/v1/tasks/" + id, "/api/v1/tasks/" + id + "/executions"} {
		status, body, _ := getAs(t, base, path, "Bearer "+fullToken(t))
		assert.Equal(t, 500, status, path)
		assert.Contains(t, body, "urn:aion:problem:internal", path)
		for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
			assert.NotContains(t, body, secret, path)
		}
	}
}
