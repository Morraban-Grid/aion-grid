package main

import (
	"net/http"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
)

// AC-028-12, AC-028-13
func TestAC_028_12_13_TheScopeAndTheDatabase(t *testing.T) {
	base, _ := startAPI(t, settings(nil))
	path := "/tasks/" + uuid.NewV7().String() + "/cancel"

	status, body := dlqCall(t, http.MethodPost, base, path, "", "")
	assert.Equal(t, 401, status)
	assert.Contains(t, body, "urn:aion:problem:unauthenticated")

	status, body = dlqCall(t, http.MethodPost, base, path, "tasks:read dlq:read dlq:write", "")
	assert.Equal(t, 403, status, "tasks:write is the scope")
	assert.Contains(t, body, "urn:aion:problem:forbidden")

	status, body = dlqCall(t, http.MethodPost, base, path, "tasks:write", "")
	assert.Equal(t, 500, status, "the database is unreachable")
	assert.Contains(t, body, "urn:aion:problem:internal")
	for _, secret := range []string{"s3cr3t", "127.0.0.1", "connect"} {
		assert.NotContains(t, body, secret)
	}
}
