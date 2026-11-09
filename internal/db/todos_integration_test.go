//go:build integration

package db

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

func TestTodoMigrationPreservesDecisionsIntegration(t *testing.T) {
	ctx, url, conn := testDatabase(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	files := fstest.MapFS{}
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") || entry.Name() >= "00011" {
			continue
		}
		data, err := migrationFiles.ReadFile("migrations/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: data}
	}
	if err := migrate(ctx, url, "up", files, logger); err != nil {
		t.Fatal(err)
	}
	legacy := `{"plan":{"title":"旧计划","assumptions":[{"id":"budget","text":"确认预算"}],"unresolved":["确认出口","确认出口"]},"confirmed_assumptions":["budget"]}`
	state := `{"messages":[],"draft":{"title":"旧草稿","assumptions":[{"id":"budget","text":"确认预算"}],"unresolved":["确认出口","确认出口"]},"confirmed_assumptions":["budget"]}`
	for _, statement := range []string{
		`INSERT INTO users (id,email,password_hash) VALUES ('owner','owner@example.com','hash')`,
		`INSERT INTO trips (id,owner_id,idea,revision) VALUES ('trip','owner','idea',8),('empty','owner','idea',1)`,
	} {
		if _, err := conn.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	legacy = strings.ReplaceAll(legacy, "确认预算", strings.Repeat("预算", 1500))
	state = strings.ReplaceAll(state, "确认预算", strings.Repeat("预算", 1500))
	if _, err := conn.Exec(ctx, `UPDATE trips SET planning_state=$1 WHERE id='trip'`, state); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO plan_versions (trip_id,publisher_id,payload) VALUES ('trip','owner',$1)`,
		`INSERT INTO trip_plan_revisions (trip_id,revision,payload,editor_id) VALUES ('trip',8,$1,'owner')`,
		`INSERT INTO trip_plan_proposals (id,trip_id,author_id,status,source,payload) VALUES ('proposal','trip','owner','awaiting_confirmation','member',$1)`,
	} {
		if _, err := conn.Exec(ctx, statement, legacy); err != nil {
			t.Fatal(err)
		}
	}
	var updated time.Time
	if err := conn.QueryRow(ctx, `SELECT updated_at FROM trips WHERE id='trip'`).Scan(&updated); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, url, "up", logger); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`SELECT payload FROM plan_versions WHERE trip_id='trip'`,
		`SELECT payload FROM trip_plan_revisions WHERE trip_id='trip'`,
		`SELECT payload FROM trip_plan_proposals WHERE id='proposal'`,
	} {
		var raw []byte
		if err := conn.QueryRow(ctx, query).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var saved storedVersion
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		if len(saved.Draft.Todos) != 3 || len(saved.Confirmed) != 1 || saved.Confirmed[0] != "assumption:budget" || saved.Draft.Todos[1].ID == saved.Draft.Todos[2].ID {
			t.Fatalf("lost decisions: %s", raw)
		}
		if err := saved.Draft.ValidateTodos(); err != nil {
			t.Fatalf("migration invalidated a legacy decision: %v", err)
		}
		if len([]rune(saved.Draft.Todos[0].Description)) != 3000 {
			t.Fatal("migration truncated legacy decision text")
		}
		if saved.Draft.WithTodoStatuses(saved.Confirmed).Todos[0].Status != plan.TodoResolved || !saved.Draft.HasBlockingTodos(saved.Confirmed) {
			t.Fatalf("changed decision readiness: %s", raw)
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		if _, exists := fields["confirmed_assumptions"]; exists {
			t.Fatal("legacy confirmation field retained")
		}
		_ = json.Unmarshal(fields["plan"], &fields)
		if _, exists := fields["unresolved"]; exists {
			t.Fatal("legacy unresolved retained")
		}
		if _, exists := fields["assumptions"]; exists {
			t.Fatal("legacy assumptions retained")
		}
	}
	var raw []byte
	var revision int64
	var after time.Time
	if err := conn.QueryRow(ctx, `SELECT planning_state,revision,updated_at FROM trips WHERE id='trip'`).Scan(&raw, &revision, &after); err != nil {
		t.Fatal(err)
	}
	var planning storedPlanning
	if err := json.Unmarshal(raw, &planning); err != nil {
		t.Fatal(err)
	}
	if planning.Draft == nil || len(planning.Draft.Todos) != 3 || planning.Confirmed[0] != "assumption:budget" || revision != 8 || !updated.Equal(after) {
		t.Fatalf("changed planning snapshot: %s", raw)
	}
	if err := conn.QueryRow(ctx, `SELECT planning_state FROM trips WHERE id='empty'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var empty storedPlanning
	if err := json.Unmarshal(raw, &empty); err != nil || empty.Draft != nil || empty.Confirmed == nil {
		t.Fatalf("invalid empty state: %s %v", raw, err)
	}
	if err := Migrate(ctx, url, "down", logger); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := conn.QueryRow(ctx, `SELECT jsonb_array_length(payload->'plan'->'unresolved') FROM plan_versions WHERE trip_id='trip'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("rollback lost pending questions: %d %v", count, err)
	}
	if err := Migrate(ctx, url, "up", logger); err != nil {
		t.Fatal(err)
	}
}
