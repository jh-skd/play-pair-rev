// Package db isolates PostgreSQL connections, generated queries, and migrations.
package db

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
)

// Store owns the application's PostgreSQL connection pool.
type Store struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// Open connects to PostgreSQL and verifies it before transferring pool ownership.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	config, err := parseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	store := &Store{pool: pool, queries: sqlc.New(pool)}
	if err := store.CheckReady(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return store, nil
}

func parseConfig(databaseURL string) (*pgxpool.Config, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" {
		return nil, errors.New("DATABASE_URL must be a PostgreSQL URL with a host")
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// pgx parsing errors can contain the full connection string.
		return nil, errors.New("invalid DATABASE_URL connection options")
	}
	config.ConnConfig.ConnectTimeout = 5 * time.Second
	return config, nil
}

// CheckReady performs a round trip using the same queries and pool as application data.
func (s *Store) CheckReady(ctx context.Context) error {
	if err := s.queries.CheckReady(ctx); err != nil {
		return fmt.Errorf("database readiness: %w", err)
	}
	return nil
}

// Close releases the pool after its consumers have stopped.
func (s *Store) Close() {
	s.pool.Close()
}
