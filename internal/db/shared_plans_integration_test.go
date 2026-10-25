//go:build integration

package db

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func TestSharedPlanReadAndSaveIntegration(t *testing.T) {
	store, _ := migratedStore(t)
	ctx := t.Context()

	accounts, err := user.New(store)
	if err != nil {
		t.Fatal(err)
	}
	register := func(email string) string {
		t.Helper()
		account, err := accounts.Register(ctx, email, "long-test-password")
		if err != nil {
			t.Fatal(err)
		}
		return account.ID
	}
	ownerID := register("shared-owner@example.com")
	memberID := register("shared-member@example.com")
	outsiderID := register("shared-outsider@example.com")

	project, err := trip.New(store).Create(ctx, ownerID, "杭州一日游")
	if err != nil {
		t.Fatal(err)
	}
	shared := sharedplan.New(store)

	if _, err := shared.Get(ctx, ownerID, project.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("unpublished trip: %v", err)
	}

	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var draft plan.Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		t.Fatal(err)
	}

	planner := planning.New(store, testGenerator{draft: &draft}, time.Second)
	state, err := planner.Discuss(ctx, ownerID, project.ID, project.Revision, "两人预算400元", nil)
	if err != nil {
		t.Fatal(err)
	}
	state, err = planner.Confirm(ctx, ownerID, project.ID, state.Revision, []string{"budget"})
	if err != nil {
		t.Fatal(err)
	}
	state, err = planner.Publish(ctx, ownerID, project.ID, state.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if state.Published == nil {
		t.Fatal("missing published V1")
	}

	// A registered user has no access until they accept an invitation.
	if _, err := shared.Get(ctx, memberID, project.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("user without membership: %v", err)
	}

	invitations := collaboration.New(store)
	invitation, err := invitations.Create(ctx, ownerID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := invitations.Accept(ctx, memberID, invitation.Token); err != nil {
		t.Fatal(err)
	}

	for _, actorID := range []string{ownerID, memberID} {
		current, err := shared.Get(ctx, actorID, project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.TripID != project.ID || current.Revision != state.Revision {
			t.Fatal("incorrect trip or revision")
		}
		if !reflect.DeepEqual(current.Plan, state.Published.Draft) ||
			!reflect.DeepEqual(current.Confirmed, state.Published.Confirmed) {
			t.Fatal("current plan does not match V1")
		}
		if current.EditorID != ownerID ||
			!current.UpdatedAt.Equal(state.Published.PublishedAt) {
			t.Fatal("fallback metadata does not match V1 publication")
		}
	}

	if _, err := shared.Get(ctx, outsiderID, project.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("outsider access: %v", err)
	}
	if _, err := shared.Get(ctx, ownerID, "missing-trip"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("missing trip: %v", err)
	}
	if _, err := shared.Get(ctx, "", project.ID); !errors.Is(err, fault.Unauthenticated) {
		t.Fatalf("missing authentication: %v", err)
	}

	var revisions int
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM trip_plan_revisions WHERE trip_id = $1",
		project.ID,
	).Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if revisions != 0 {
		t.Fatal("reading V1 must not create editing records")
	}
	// A member saves the first shared edit.
	edited := state.Published.Draft
	edited.Title = "成员调整后的杭州一日游"

	first, err := shared.Save(ctx, memberID, project.ID, sharedplan.SaveInput{
		Revision:  state.Revision,
		Plan:      edited,
		Confirmed: append([]string{}, state.Published.Confirmed...),
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Revision != state.Revision+1 ||
		first.EditorID != memberID ||
		first.UpdatedAt.IsZero() {
		t.Fatal("incorrect saved revision or edit metadata")
	}
	if !reflect.DeepEqual(first.Plan, edited) {
		t.Fatal("saved plan differs from the submitted plan")
	}

	// The owner sees the member's saved content.
	current, err := shared.Get(ctx, ownerID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(current, first) {
		t.Fatal("reading the current plan did not return the latest snapshot")
	}

	// Shared editing must not change V1.
	m1, err := planner.Get(ctx, ownerID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m1.Published, state.Published) {
		t.Fatal("shared editing changed the immutable V1")
	}

	// A request based on the old revision must not overwrite this edit.
	if _, err := shared.Save(ctx, ownerID, project.ID, sharedplan.SaveInput{
		Revision:  state.Revision,
		Plan:      edited,
		Confirmed: first.Confirmed,
	}); !errors.Is(err, fault.Conflict) {
		t.Fatalf("stale save: %v", err)
	}

	if _, err := shared.Save(ctx, outsiderID, project.ID, sharedplan.SaveInput{
		Revision:  first.Revision,
		Plan:      edited,
		Confirmed: first.Confirmed,
	}); !errors.Is(err, fault.NotFound) {
		t.Fatalf("outsider save: %v", err)
	}

	// This candidate is complete but removes existing requirements.
	changedRequirements := edited
	changedRequirements.Requirements = []string{"一条全新的要求"}
	if _, err := shared.Save(ctx, memberID, project.ID, sharedplan.SaveInput{
		Revision:  first.Revision,
		Plan:      changedRequirements,
		Confirmed: first.Confirmed,
	}); !errors.Is(err, fault.Invalid) {
		t.Fatalf("save removed existing requirements: %v", err)
	}

	// Rejected writes must change neither the current state nor history.
	afterFailures, err := shared.Get(ctx, ownerID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterFailures, first) {
		t.Fatal("rejected save changed the current state")
	}
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM trip_plan_revisions WHERE trip_id = $1",
		project.ID,
	).Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if revisions != 1 {
		t.Fatalf("expected one successful edit record, got %d", revisions)
	}
	// A second edit advances the revision and preserves the first snapshot.
	secondPlan := first.Plan
	secondPlan.Title = "发起人再次调整后的计划"
	second, err := shared.Save(ctx, ownerID, project.ID, sharedplan.SaveInput{
		Revision:  first.Revision,
		Plan:      secondPlan,
		Confirmed: first.Confirmed,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != first.Revision+1 || second.EditorID != ownerID {
		t.Fatal("incorrect second revision or editor")
	}

	for _, expected := range []sharedplan.State{first, second} {
		var payload []byte
		var editorID string
		if err := store.pool.QueryRow(ctx,
			`SELECT payload, editor_id
			 FROM trip_plan_revisions
			 WHERE trip_id = $1 AND revision = $2`,
			project.ID, expected.Revision,
		).Scan(&payload, &editorID); err != nil {
			t.Fatal(err)
		}

		var stored storedVersion
		if err := json.Unmarshal(payload, &stored); err != nil {
			t.Fatal(err)
		}
		if editorID != expected.EditorID ||
			!reflect.DeepEqual(stored.Draft, expected.Plan) ||
			!reflect.DeepEqual(stored.Confirmed, expected.Confirmed) {
			t.Fatal("saved history was changed or recorded incorrectly")
		}
	}
	// Two users submit different plans based on the same revision.
	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	type saveResult struct {
		state sharedplan.State
		err   error
	}
	results := make(chan saveResult, 2)
	start := make(chan struct{})

	for _, actorID := range []string{ownerID, memberID} {
		go func(actor string) {
			<-start
			candidate := second.Plan
			candidate.Title = "并发编辑：" + actor

			saved, err := shared.Save(writeCtx, actor, project.ID, sharedplan.SaveInput{
				Revision:  second.Revision,
				Plan:      candidate,
				Confirmed: second.Confirmed,
			})
			results <- saveResult{state: saved, err: err}
		}(actorID)
	}
	close(start)

	successes, conflicts := 0, 0
	var winner sharedplan.State
	for i := 0; i < 2; i++ {
		select {
		case result := <-results:
			switch {
			case result.err == nil:
				successes++
				winner = result.state
			case errors.Is(result.err, fault.Conflict):
				conflicts++
			default:
				t.Fatalf("unexpected concurrent save error: %v", result.err)
			}
		case <-writeCtx.Done():
			t.Fatalf("concurrent saves did not finish: %v", writeCtx.Err())
		}
	}

	if successes != 1 || conflicts != 1 {
		t.Fatalf("expected one success and one conflict, got %d and %d",
			successes, conflicts)
	}
	if winner.Revision != second.Revision+1 {
		t.Fatal("concurrent saves advanced the revision incorrectly")
	}

	final, err := shared.Get(ctx, memberID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(final, winner) {
		t.Fatal("current plan does not match the successful save")
	}

	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM trip_plan_revisions WHERE trip_id = $1",
		project.ID,
	).Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if revisions != 3 {
		t.Fatalf("expected three successful edit records, got %d", revisions)
	}
}
