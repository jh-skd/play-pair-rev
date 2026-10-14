package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations
var migrationFiles embed.FS

// Migrate runs an explicit migration operation independently of server startup.
func Migrate(ctx context.Context, databaseURL, command string, logger *slog.Logger) error {
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("open embedded migrations: %w", err)
	}
	return migrate(ctx, databaseURL, command, files, logger)
}

func migrate(ctx context.Context, databaseURL, command string, files fs.FS, logger *slog.Logger) error {
	if command != "up" && command != "down" && command != "status" {
		return errors.New("migration command must be up, down, or status")
	}
	config, err := parseConfig(databaseURL)
	if err != nil {
		return err
	}
	conn := stdlib.OpenDB(*config.ConnConfig)
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	if err := conn.PingContext(ctx); err != nil {
		return fmt.Errorf("connect for migrations: %w", err)
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("create migration lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files,
		goose.WithDisableGlobalRegistry(true), goose.WithSessionLocker(locker), goose.WithSlog(logger))
	if errors.Is(err, goose.ErrNoMigrations) {
		logger.Info("no database migrations")
		return nil
	}
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	switch command {
	case "up":
		_, err = provider.Up(ctx)
	case "down":
		_, err = provider.Down(ctx)
	case "status":
		var statuses []*goose.MigrationStatus
		statuses, err = provider.Status(ctx)
		if err == nil {
			for _, status := range statuses {
				logger.Info("database migration", "version", status.Source.Version, "state", status.State)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("migration %s: %w", command, err)
	}
	return nil
}
