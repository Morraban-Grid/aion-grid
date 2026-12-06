//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AC-014-01
func TestAC_014_01_ClientOfToken(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	submitWith := func(client, body, key string) (int, string) {
		return submitAs(t, base, "Bearer "+tokenWith(t, client, "tasks:write", nil), body, key)
	}

	status, body := submitWith("client-a", `{"type":"chaos.run","payload":{"sleep_ms":1}}`, "shared-key")
	require.Equal(t, 202, status, body)
	id := decode(t, body).ID
	var owner, keyOwner string
	require.NoError(t, pool.QueryRow(context.Background(), `select client_id from tasks where id = $1`, id).Scan(&owner))
	require.NoError(t, pool.QueryRow(context.Background(), `select client_id from idempotency_keys where task_id = $1`, id).Scan(&keyOwner))
	assert.Equal(t, "client-a", owner)
	assert.Equal(t, "client-a", keyOwner)

	// The same key of another client is another key; the same client with another body conflicts.
	status, body = submitWith("client-b", `{"type":"chaos.run","payload":{"sleep_ms":2}}`, "shared-key")
	assert.Equal(t, 202, status, body)
	assert.NotEqual(t, id, decode(t, body).ID)
	status, _ = submitWith("client-a", `{"type":"chaos.run","payload":{"sleep_ms":2}}`, "shared-key")
	assert.Equal(t, 409, status)
	status, body = submitWith("client-a", `{"type":"chaos.run","payload":{"sleep_ms":1}}`, "shared-key")
	assert.Equal(t, 200, status, body)
	assert.Equal(t, id, decode(t, body).ID)

	var count int
	require.NoError(t, pool.QueryRow(context.Background(), `select count(*) from tasks`).Scan(&count))
	assert.Equal(t, 2, count)
}

// AC-014-02, AC-014-05: nothing is stored when the scope is missing.
func TestAC_014_02_ReadScope(t *testing.T) {
	base, pool, _ := migratedAPI(t)
	status, body := submit(t, base, chaosTask, "")
	require.Equal(t, 202, status, body)
	id := decode(t, body).ID
	reader := "Bearer " + tokenWith(t, "reader", "tasks:read", nil)

	for _, path := range []string{"/api/v1/tasks", "/api/v1/tasks/" + id, "/api/v1/tasks/" + id + "/executions", "/api/v1/task-types"} {
		status, body, _ := getAs(t, base, path, reader)
		assert.Equal(t, 200, status, "%s: %s", path, body)
	}
	status, body = submitAs(t, base, reader, chaosTask, "")
	assert.Equal(t, 403, status, body)
	status, body = submitAs(t, base, "", chaosTask, "")
	assert.Equal(t, 401, status, body)

	var count int
	require.NoError(t, pool.QueryRow(context.Background(), `select count(*) from tasks`).Scan(&count))
	assert.Equal(t, 1, count)
	require.NoError(t, pool.QueryRow(context.Background(), `select count(*) from outbox_events`).Scan(&count))
	assert.Equal(t, 1, count)
}
