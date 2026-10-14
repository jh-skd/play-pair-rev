//go:build integration

package db

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
)

func testDatabase(t *testing.T) (context.Context, string, *pgx.Conn) {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("TEST_DATABASE_URL is required for integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema := "skeleton_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		conn.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanupCtx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("clean up test schema: %v", err)
		}
		if err := conn.Close(cleanupCtx); err != nil {
			t.Errorf("close test connection: %v", err)
		}
	})
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	if _, err := conn.Exec(ctx, "SET search_path TO "+identifier); err != nil {
		t.Fatal(err)
	}
	return ctx, u.String(), conn
}

func TestStoreIntegration(t *testing.T) {
	ctx, databaseURL, _ := testDatabase(t)
	store, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.CheckReady(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check = %v", err)
	}
	store.Close()
	if err := store.CheckReady(ctx); err == nil {
		t.Fatal("closed store must not be ready")
	}
}

func TestMigrationsIntegration(t *testing.T) {
	ctx, databaseURL, conn := testDatabase(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := Migrate(ctx, databaseURL, "up", logger); err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{
		"00001_test.sql": {Data: []byte("-- +goose Up\nCREATE TABLE migration_test (id bigint PRIMARY KEY);\n-- +goose Down\nDROP TABLE migration_test;\n")},
	}
	for _, command := range []string{"up", "up", "status"} {
		if err := migrate(ctx, databaseURL, command, files, logger); err != nil {
			t.Fatal(err)
		}
	}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass('migration_test') IS NOT NULL").Scan(&exists); err != nil || !exists {
		t.Fatalf("migrated table exists = %v, error = %v", exists, err)
	}
	files["00002_failure.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE rollback_test (id bigint);\nSELECT missing_migration_function();\n-- +goose Down\nDROP TABLE rollback_test;\n")}
	if err := migrate(ctx, databaseURL, "up", files, logger); err == nil {
		t.Fatal("failing migration must report an error")
	}
	if err := conn.QueryRow(ctx, "SELECT to_regclass('rollback_test') IS NOT NULL").Scan(&exists); err != nil || exists {
		t.Fatalf("failed migration was not rolled back: exists = %v, error = %v", exists, err)
	}
	delete(files, "00002_failure.sql")
	if err := migrate(ctx, databaseURL, "down", files, logger); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, "SELECT to_regclass('migration_test') IS NOT NULL").Scan(&exists); err != nil || exists {
		t.Fatalf("rolled-back table exists = %v, error = %v", exists, err)
	}
}
