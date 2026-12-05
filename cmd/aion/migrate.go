package main

import (
	"context"
	"errors"
	"io"
	"slices"

	"github.com/Morraban-Grid/aion-grid/db/migrations"
	"github.com/Morraban-Grid/aion-grid/internal/shared/config"
	"github.com/Morraban-Grid/aion-grid/internal/shared/database"
	"github.com/Morraban-Grid/aion-grid/internal/shared/observability"
)

var migrateActions = []string{"up", "down", "status"}

func isMigration(args []string) bool {
	return len(args) == 2 && args[0] == "migrate" && slices.Contains(migrateActions, args[1])
}

func migrate(ctx context.Context, action string, lookup func(string) (string, bool), stdout io.Writer) error {
	// Only the log level is read from the general settings: the others do not matter here.
	settings, err := config.Load(func(name string) (string, bool) {
		if name != "AION_LOG_LEVEL" {
			return "", false
		}
		return lookup(name)
	})
	if err != nil {
		return err
	}
	url, _ := lookup("AION_DATABASE_URL")
	if url == "" {
		return errors.New("AION_DATABASE_URL: expected a value")
	}
	logger := observability.NewLogger(stdout, "aion", "migrate", settings.LogLevel)
	return database.Migrate(ctx, url, migrations.Files, action, logger)
}
