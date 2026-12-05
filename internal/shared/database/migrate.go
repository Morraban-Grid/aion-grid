package database

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const connectTimeout = 10 * time.Second

// Migrate runs the migration action "up", "down" or "status" with the migrations in files.
// Its errors never repeat the URL.
func Migrate(ctx context.Context, url string, files fs.FS, action string, logger *slog.Logger) error {
	config, err := pgx.ParseConfig(url)
	if err != nil {
		return errors.New("AION_DATABASE_URL: expected a postgres:// URL")
	}
	db := stdlib.OpenDB(*config)
	defer func() { _ = db.Close() }()

	pingCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return errors.New("AION_DATABASE_URL: cannot connect to the database")
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, files)
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	switch action {
	case "up":
		return up(ctx, provider, logger)
	case "down":
		return down(ctx, provider, logger)
	case "status":
		return status(ctx, provider, logger)
	default:
		return fmt.Errorf("unknown migration action %q", action)
	}
}

func up(ctx context.Context, provider *goose.Provider, logger *slog.Logger) error {
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	for _, result := range results {
		logger.Info("migration applied", "version", result.Source.Version)
	}
	if len(results) == 0 {
		logger.Info("schema is up to date")
	}
	return nil
}

func down(ctx context.Context, provider *goose.Provider, logger *slog.Logger) error {
	result, err := provider.Down(ctx)
	if errors.Is(err, goose.ErrNoNextVersion) {
		logger.Info("no migration to revert")
		return nil
	}
	if err != nil {
		return fmt.Errorf("revert migration: %w", err)
	}
	logger.Info("migration reverted", "version", result.Source.Version)
	return nil
}

func status(ctx context.Context, provider *goose.Provider, logger *slog.Logger) error {
	migrations, err := provider.Status(ctx)
	if err != nil {
		return fmt.Errorf("read migration status: %w", err)
	}
	for _, migration := range migrations {
		logger.Info("migration", "version", migration.Source.Version, "state", string(migration.State))
	}
	return nil
}
