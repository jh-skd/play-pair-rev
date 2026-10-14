package db

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestParseConfigRejectsInvalidURLsWithoutLeakingCredentials(t *testing.T) {
	for _, value := range []string{
		"", "secret-password", "https://user:secret-password@localhost/db",
		"postgres://user:secret-password@localhost:bad/db",
		"postgres://user:secret-password@localhost/db?pool_max_conns=bad",
		"postgres:///db",
	} {
		_, err := parseConfig(value)
		if err == nil || strings.Contains(err.Error(), "secret-password") {
			t.Fatalf("invalid database URL must return a redacted error, got %v", err)
		}
	}
}

func TestMigrateRejectsUnknownCommandBeforeConnecting(t *testing.T) {
	err := Migrate(context.Background(), "", "unknown", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err == nil || !strings.Contains(err.Error(), "command") {
		t.Fatalf("migration error = %v", err)
	}
}
