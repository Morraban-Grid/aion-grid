//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

var tables = []string{
	"audit_log", "cron_schedules", "executions", "idempotency_keys", "oauth_clients",
	"outbox_events", "tasks", "users", "workers",
}

func emptyDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	container, err := postgres.Run(ctx, "postgres:18.7-alpine", postgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	return url
}

// createdTables lists the tables of the schema, without the one goose keeps.
func createdTables(t *testing.T, url string) []string {
	t.Helper()
	ctx := context.Background()
	connection, err := pgx.Connect(ctx, url)
	require.NoError(t, err)
	defer func() { _ = connection.Close(ctx) }()
	rows, err := connection.Query(ctx, `select table_name::text from information_schema.tables
		where table_schema = 'public' and table_name <> 'goose_db_version' order by 1`)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

// runMigrate runs `aion migrate <action>`, requires success and returns the log messages.
func runMigrate(t *testing.T, url, action string) []map[string]any {
	t.Helper()
	var stdout, stderr bytes.Buffer
	values := lookup(map[string]string{"AION_DATABASE_URL": url})
	code := run(context.Background(), []string{"migrate", action}, values, &stdout, &stderr)
	require.Equal(t, 0, code, stderr.String())
	var entries []map[string]any
	for line := range strings.Lines(stdout.String()) {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		assert.Equal(t, "migrate", entry["role"])
		entries = append(entries, entry)
	}
	return entries
}

func messages(entries []map[string]any) []string {
	var result []string
	for _, entry := range entries {
		result = append(result, entry["msg"].(string))
	}
	return result
}

// AC-008-01
func TestAC_008_01_Up(t *testing.T) {
	url := emptyDatabase(t)
	directory := t.TempDir()
	binary := filepath.Join(directory, "aion")
	output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput()
	require.NoError(t, err, string(output))

	command := exec.Command(binary, "migrate", "up")
	command.Dir = directory // no repository files around
	command.Env = []string{"AION_DATABASE_URL=" + url}
	output, err = command.CombinedOutput()
	require.NoError(t, err, string(output))
	assert.Equal(t, tables, createdTables(t, url))
}

// AC-008-02
func TestAC_008_02_UpTwice(t *testing.T) {
	url := emptyDatabase(t)
	assert.Contains(t, messages(runMigrate(t, url, "up")), "migration applied")
	assert.Equal(t, []string{"schema is up to date"}, messages(runMigrate(t, url, "up")))
	assert.Equal(t, tables, createdTables(t, url))
}

// AC-008-03
func TestAC_008_03_DownStatusUp(t *testing.T) {
	url := emptyDatabase(t)
	runMigrate(t, url, "up")
	assert.Equal(t, "applied", runMigrate(t, url, "status")[0]["state"])

	// Each step reverts the last migration: the retention schedule and its indexes, the index of the due
	// schedules, the cancellation column, the index of the scheduled tasks, then the schema.
	assert.Equal(t, []string{"migration reverted"}, messages(runMigrate(t, url, "down")))
	assert.Equal(t, tables, createdTables(t, url))
	assert.Equal(t, "pending", runMigrate(t, url, "status")[4]["state"])
	assert.Equal(t, []string{"migration reverted"}, messages(runMigrate(t, url, "down")))
	assert.Equal(t, tables, createdTables(t, url))
	assert.Equal(t, "pending", runMigrate(t, url, "status")[3]["state"])
	assert.Equal(t, []string{"migration reverted"}, messages(runMigrate(t, url, "down")))
	assert.Equal(t, tables, createdTables(t, url))
	assert.Equal(t, "pending", runMigrate(t, url, "status")[2]["state"])
	assert.Equal(t, []string{"migration reverted"}, messages(runMigrate(t, url, "down")))
	assert.Equal(t, tables, createdTables(t, url))
	assert.Equal(t, "pending", runMigrate(t, url, "status")[1]["state"])
	assert.Equal(t, []string{"migration reverted"}, messages(runMigrate(t, url, "down")))
	assert.Empty(t, createdTables(t, url))
	assert.Equal(t, "pending", runMigrate(t, url, "status")[0]["state"])
	assert.Equal(t, []string{"no migration to revert"}, messages(runMigrate(t, url, "down")))

	runMigrate(t, url, "up")
	assert.Equal(t, tables, createdTables(t, url))
}
