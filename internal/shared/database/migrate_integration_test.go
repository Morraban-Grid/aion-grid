//go:build integration

package database_test

import (
	"context"
	"log/slog"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
)

// Edge case of spec 008: a migration that fails leaves no partial change.
func TestMigrationFailureLeavesNothing(t *testing.T) {
	ctx := context.Background()
	container, err := postgres.Run(ctx, "postgres:18.7-alpine", postgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	broken := fstest.MapFS{"00001_broken.sql": {Data: []byte(
		"-- +goose Up\ncreate table half (id integer);\nselect * from missing;\n-- +goose Down\ndrop table half;\n",
	)}}
	assert.Error(t, database.Migrate(ctx, url, broken, "up", slog.New(slog.DiscardHandler)))

	connection, err := pgx.Connect(ctx, url)
	require.NoError(t, err)
	defer func() { _ = connection.Close(ctx) }()
	var exists bool
	require.NoError(t, connection.QueryRow(ctx, "select to_regclass('public.half') is not null").Scan(&exists))
	assert.False(t, exists)
}
