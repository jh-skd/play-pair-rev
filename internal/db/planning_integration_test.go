//go:build integration

package db

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type testGenerator struct{ draft *plan.Draft }

func (g testGenerator) Generate(context.Context, planning.Input) (planning.Output, error) {
	return planning.Output{Reply: "请确认预算", Draft: g.draft}, nil
}
func TestPlanningTransactionsIntegration(t *testing.T) {
	store, _ := migratedStore(t)
	ctx := t.Context()
	users, err := user.New(store)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := users.Register(ctx, "planner@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}
	trips := trip.New(store)
	project, err := trips.Create(ctx, owner.ID, "杭州一日游")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var d plan.Draft
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	service := planning.New(store, testGenerator{&d}, time.Second)
	state, err := service.Discuss(ctx, owner.ID, project.ID, 1, "两人预算400元", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(ctx, "intruder", project.ID); !errors.Is(err, fault.NotFound) {
		t.Fatal(err)
	}
	if _, err := service.Publish(ctx, owner.ID, project.ID, state.Revision); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
	state, err = service.Confirm(ctx, owner.ID, project.ID, state.Revision, []string{"budget"})
	if err != nil {
		t.Fatal(err)
	}
	// Two clients attempt publication at the same revision; both obtain the same immutable V1.
	results := make(chan planning.State, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			published, err := service.Publish(ctx, owner.ID, project.ID, state.Revision)
			results <- published
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var first *planning.Version
	for result := range results {
		if result.Published == nil {
			t.Fatal("missing publication")
		}
		if first != nil && !first.PublishedAt.Equal(result.Published.PublishedAt) {
			t.Fatal("duplicate versions")
		}
		first = result.Published
	}
	published, err := service.Get(ctx, owner.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trips.UpdateIdea(ctx, owner.ID, project.ID, published.Revision, "change"); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
	if _, err := service.Discuss(ctx, owner.ID, project.ID, published.Revision, "change", nil); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
	if _, err := service.Confirm(ctx, owner.ID, project.ID, published.Revision, []string{}); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
	second, err := trips.Create(ctx, owner.ID, "第二个点子")
	if err != nil {
		t.Fatal(err)
	}
	state, err = service.Discuss(ctx, owner.ID, second.ID, 1, "draft", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trips.UpdateIdea(ctx, owner.ID, second.ID, state.Revision, "新点子"); err != nil {
		t.Fatal(err)
	}
	reset, err := service.Get(ctx, owner.ID, second.ID)
	if err != nil || reset.Draft != nil || len(reset.Messages) != 0 || len(reset.Confirmed) != 0 {
		t.Fatalf("reset: %+v %v", reset, err)
	}
	// Optimistic concurrency admits only one write at a revision.
	success, conflict := 0, 0
	errs = make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.MutatePlanning(ctx, owner.ID, second.ID, reset.Revision, func(state *planning.State) error {
				state.Messages = append(state.Messages, planning.Message{Role: "user", Content: "new"})
				return nil
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err == nil {
			success++
		} else if errors.Is(err, fault.Conflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success=%d conflict=%d", success, conflict)
	}
	third, err := trips.Create(ctx, owner.ID, "timestamp precision")
	if err != nil {
		t.Fatal(err)
	}
	created, err := store.MutatePlanning(ctx, owner.ID, third.ID, 1, func(state *planning.State) error {
		state.Published = &planning.Version{Number: 1, Draft: d, Confirmed: []string{"budget"}, PublisherID: owner.ID, PublishedAt: time.Date(2026, 10, 14, 8, 0, 0, 123456789, time.UTC)}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, read, err := store.GetPlanning(ctx, owner.ID, third.ID)
	if err != nil || !created.Published.PublishedAt.Equal(read.Published.PublishedAt) {
		t.Fatalf("publication timestamp changed: %v %v", created.Published, err)
	}
}
func TestProductionMigrationsRoundTripIntegration(t *testing.T) {
	ctx, url, conn := testDatabase(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	run := func(action string) {
		t.Helper()
		if err := Migrate(ctx, url, action, logger); err != nil {
			t.Fatal(err)
		}
	}

	checkTables := func(want bool) {
		t.Helper()
		var users, versions, shared bool
		err := conn.QueryRow(ctx, `
			SELECT
				to_regclass('users') IS NOT NULL,
				to_regclass('plan_versions') IS NOT NULL,
				to_regclass('trip_plan_revisions') IS NOT NULL
		`).Scan(&users, &versions, &shared)
		if err != nil {
			t.Fatal(err)
		}
		if users != want || versions != want || shared != want {
			t.Fatalf("want tables present=%t; users=%t versions=%t shared=%t",
				want, users, versions, shared)
		}
	}

	run("up")
	run("up")
	checkTables(true)

	for i := 0; i < 11; i++ {
		run("down")
	}
	checkTables(false)

	run("up")
	checkTables(true)
}
