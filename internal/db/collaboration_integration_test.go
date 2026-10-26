//go:build integration

package db

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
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
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func TestCreateInvitationIntegration(t *testing.T) {
	store, _ := migratedStore(t)
	ctx := t.Context()

	users, err := user.New(store)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := users.Register(ctx, "invite-owner@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := users.Register(ctx, "invite-guest@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}
	project, err := trip.New(store).Create(ctx, owner.ID, "杭州一日游")
	if err != nil {
		t.Fatal(err)
	}
	invitations := collaboration.New(store)

	// Invitations are unavailable until V1 has been published.
	if _, err := invitations.Create(ctx, owner.ID, project.ID); !errors.Is(err, fault.Conflict) {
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
	state, err := planner.Discuss(ctx, owner.ID, project.ID, project.Revision, "两人预算400元", nil)
	if err != nil {
		t.Fatal(err)
	}
	state, err = planner.Confirm(ctx, owner.ID, project.ID, state.Revision, []string{"budget"})
	if err != nil {
		t.Fatal(err)
	}
	state, err = planner.Publish(ctx, owner.ID, project.ID, state.Revision)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := invitations.Create(ctx, guest.ID, project.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("non-owner: %v", err)
	}
	if _, err := invitations.Create(ctx, owner.ID, "missing"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("missing trip: %v", err)
	}

	first, err := invitations.Create(ctx, owner.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(first.Token))
	saved, err := store.queries.GetInvitationByTokenHash(ctx, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID != first.Invitation.ID ||
		saved.TripID != project.ID ||
		saved.CreatedBy != owner.ID {
		t.Fatal("saved invitation has incorrect identity")
	}
	if !saved.CreatedAt.Time.Equal(first.Invitation.CreatedAt) ||
		!saved.ExpiresAt.Time.Equal(first.Invitation.ExpiresAt) ||
		saved.RevokedAt.Valid {
		t.Fatal("returned invitation does not match persisted timestamps")
	}

	second, err := invitations.Create(ctx, owner.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if second.Token == first.Token || second.Invitation.ID == first.Invitation.ID {
		t.Fatal("separate invitations must have distinct identities and tokens")
	}
	if _, err := store.queries.GetInvitationByTokenHash(ctx, hash[:]); err != nil {
		t.Fatalf("creating another invitation invalidated the first: %v", err)
	}

	current, err := trip.New(store).Get(ctx, owner.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != state.Revision {
		t.Fatal("creating invitations must not change the plan revision")
	}

	// A stale revision must be rejected without inserting an invitation.
	stale := first.Invitation
	stale.ID = "stale-invitation"
	staleHash := sha256.Sum256([]byte("stale-invitation-test"))
	stale.TokenHash = staleHash[:]

	if _, err := store.CreateInvitation(ctx, stale, state.Revision-1); !errors.Is(err, fault.Conflict) {
		t.Fatalf("stale revision: %v", err)
	}
	if _, err := store.queries.GetInvitationByTokenHash(ctx, staleHash[:]); !errors.Is(databaseError(err), fault.NotFound) {
		t.Fatalf("stale invitation was persisted or lookup failed: %v", err)
	}
	// One invitation admits multiple users; repeated acceptance adds no duplicate.
	another, err := users.Register(ctx, "another-guest@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}

	for _, userID := range []string{guest.ID, guest.ID, another.ID} {
		tripID, err := invitations.Accept(ctx, userID, first.Token)
		if err != nil {
			t.Fatal(err)
		}
		if tripID != project.ID {
			t.Fatalf("joined unexpected trip: %s", tripID)
		}
	}

	var members int
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM trip_members WHERE trip_id = $1",
		project.ID,
	).Scan(&members); err != nil {
		t.Fatal(err)
	}
	if members != 2 {
		t.Fatalf("expected two distinct members, got %d", members)
	}

	if _, err := invitations.Accept(ctx, "", first.Token); !errors.Is(err, fault.Unauthenticated) {
		t.Fatalf("missing authentication: %v", err)
	}
	if _, err := invitations.Accept(ctx, owner.ID, "***"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("malformed token: %v", err)
	}

	// Set up a revoked invitation directly; the revocation service is tested separately.
	if _, err := store.pool.Exec(ctx,
		"UPDATE trip_invitations SET revoked_at = now() WHERE id = $1",
		first.Invitation.ID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := invitations.Accept(ctx, owner.ID, first.Token); !errors.Is(err, fault.NotFound) {
		t.Fatalf("revoked invitation: %v", err)
	}

	// Set up an expired invitation without waiting for real time to pass.
	if _, err := store.pool.Exec(ctx,
		"UPDATE trip_invitations SET expires_at = now() - interval '1 second' WHERE id = $1",
		second.Invitation.ID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := invitations.Accept(ctx, owner.ID, second.Token); !errors.Is(err, fault.NotFound) {
		t.Fatalf("expired invitation: %v", err)
	}

	var ownerMembers int
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM trip_members WHERE trip_id = $1 AND user_id = $2",
		project.ID, owner.ID,
	).Scan(&ownerMembers); err != nil {
		t.Fatal(err)
	}
	if ownerMembers != 0 {
		t.Fatal("rejected acceptance must not insert a member")
	}
	// Use a fresh invitation to test the actual revocation service.
	third, err := invitations.Create(ctx, owner.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := invitations.Revoke(ctx, guest.ID, project.ID, third.Invitation.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("non-owner revocation: %v", err)
	}
	if err := invitations.Revoke(ctx, owner.ID, "missing-trip", third.Invitation.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("wrong-trip revocation: %v", err)
	}
	if err := invitations.Revoke(ctx, owner.ID, project.ID, "missing-invitation"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("missing invitation: %v", err)
	}

	thirdHash := sha256.Sum256([]byte(third.Token))
	active, err := store.queries.GetInvitationByTokenHash(ctx, thirdHash[:])
	if err != nil {
		t.Fatal(err)
	}
	if active.RevokedAt.Valid {
		t.Fatal("rejected revocation must not change the invitation")
	}

	if err := invitations.Revoke(ctx, owner.ID, project.ID, third.Invitation.ID); err != nil {
		t.Fatal(err)
	}
	revoked, err := store.queries.GetInvitationByTokenHash(ctx, thirdHash[:])
	if err != nil {
		t.Fatal(err)
	}
	if !revoked.RevokedAt.Valid {
		t.Fatal("revocation timestamp was not saved")
	}

	if err := invitations.Revoke(ctx, owner.ID, project.ID, third.Invitation.ID); err != nil {
		t.Fatalf("repeated revocation: %v", err)
	}
	repeated, err := store.queries.GetInvitationByTokenHash(ctx, thirdHash[:])
	if err != nil {
		t.Fatal(err)
	}
	if !repeated.RevokedAt.Valid ||
		!repeated.RevokedAt.Time.Equal(revoked.RevokedAt.Time) {
		t.Fatal("repeated revocation changed the original timestamp")
	}

	if _, err := invitations.Accept(ctx, owner.ID, third.Token); !errors.Is(err, fault.NotFound) {
		t.Fatalf("accepting a revoked invitation: %v", err)
	}

	var remainingMembers int
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM trip_members WHERE trip_id = $1",
		project.ID,
	).Scan(&remainingMembers); err != nil {
		t.Fatal(err)
	}
	if remainingMembers != 2 {
		t.Fatalf("revocation changed membership or rejected acceptance inserted a member: %d", remainingMembers)
	}
	// Preview returns V1 without adding a member.
	previewInvite, err := invitations.Create(ctx, owner.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := invitations.Preview(ctx, previewInvite.Token)
	if err != nil {
		t.Fatal(err)
	}
	if preview.TripID != project.ID || preview.Idea != project.Idea {
		t.Fatal("preview identifies the wrong trip")
	}
	if state.Published == nil ||
		!reflect.DeepEqual(preview.Version, *state.Published) {
		t.Fatal("preview does not match the published V1")
	}

	var membersAfterPreview int
	if err := store.pool.QueryRow(ctx,
		"SELECT count(*) FROM trip_members WHERE trip_id = $1",
		project.ID,
	).Scan(&membersAfterPreview); err != nil {
		t.Fatal(err)
	}
	if membersAfterPreview != 2 {
		t.Fatal("preview changed membership")
	}

	unknownToken := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for _, token := range []string{"", "***", unknownToken} {
		if _, err := invitations.Preview(ctx, token); !errors.Is(err, fault.NotFound) {
			t.Fatalf("invalid or unknown preview token: %v", err)
		}
	}

	if err := invitations.Revoke(ctx, owner.ID, project.ID, previewInvite.Invitation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := invitations.Preview(ctx, previewInvite.Token); !errors.Is(err, fault.NotFound) {
		t.Fatalf("revoked invitation preview: %v", err)
	}

	expiringInvite, err := invitations.Create(ctx, owner.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx,
		"UPDATE trip_invitations SET expires_at = now() - interval '1 second' WHERE id = $1",
		expiringInvite.Invitation.ID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := invitations.Preview(ctx, expiringInvite.Token); !errors.Is(err, fault.NotFound) {
		t.Fatalf("expired invitation preview: %v", err)
	}
	// Accepted members can read the trip and find it in their lists.
	tripService := trip.New(store)
	for _, memberID := range []string{guest.ID, another.ID} {
		accessible, err := tripService.Get(ctx, memberID, project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if accessible.ID != project.ID || accessible.OwnerID != owner.ID {
			t.Fatal("member received incorrect trip metadata")
		}

		list, err := tripService.List(ctx, memberID, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].ID != project.ID {
			t.Fatal("joined trip is missing or duplicated in member list")
		}
	}

	// Knowing a trip ID does not grant access.
	outsider, err := users.Register(
		ctx, "outsider@example.com", "long-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tripService.Get(ctx, outsider.ID, project.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("outsider trip access: %v", err)
	}
	outsiderTrips, err := tripService.List(ctx, outsider.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(outsiderTrips) != 0 {
		t.Fatal("outsider can list another user's trip")
	}

	// Membership in one trip does not grant access to the owner's other trips.
	privateTrip, err := tripService.Create(ctx, owner.ID, "私人点子")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tripService.Get(ctx, guest.ID, privateTrip.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("member accessed a different private trip: %v", err)
	}
	memberTrips, err := tripService.List(ctx, guest.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(memberTrips) != 1 || memberTrips[0].ID != project.ID {
		t.Fatal("member list includes an unrelated private trip")
	}

	// The owner retains access to both trips.
	ownerTrips, err := tripService.List(ctx, owner.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ownerTrips) != 2 {
		t.Fatal("owner list does not include both trips")
	}

	// Reading trip metadata does not expose M1 planning or enable idea changes.
	if _, err := planner.Get(ctx, guest.ID, project.ID); !errors.Is(err, fault.NotFound) {
		t.Fatalf("member accessed private M1 planning: %v", err)
	}
	if _, err := tripService.UpdateIdea(
		ctx, guest.ID, project.ID, state.Revision, "成员修改点子",
	); !errors.Is(err, fault.NotFound) {
		t.Fatalf("member changed the owner's M1 idea: %v", err)
	}
	t.Run("accept races with revoke", func(t *testing.T) {
		racingUser, err := users.Register(
			t.Context(), "racing-guest@example.com", "long-test-password",
		)
		if err != nil {
			t.Fatal(err)
		}
		invite, err := invitations.Create(t.Context(), owner.ID, project.ID)
		if err != nil {
			t.Fatal(err)
		}

		raceCtx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		type acceptResult struct {
			tripID string
			err    error
		}
		accepted := make(chan acceptResult, 1)
		revoked := make(chan error, 1)
		start := make(chan struct{})

		go func() {
			<-start
			tripID, err := invitations.Accept(
				raceCtx, racingUser.ID, invite.Token,
			)
			accepted <- acceptResult{tripID: tripID, err: err}
		}()
		go func() {
			<-start
			revoked <- invitations.Revoke(
				raceCtx, owner.ID, project.ID, invite.Invitation.ID,
			)
		}()
		close(start)

		var result acceptResult
		select {
		case result = <-accepted:
		case <-raceCtx.Done():
			t.Fatalf("accept did not finish: %v", raceCtx.Err())
		}
		select {
		case err := <-revoked:
			if err != nil {
				t.Fatalf("revoke failed: %v", err)
			}
		case <-raceCtx.Done():
			t.Fatalf("revoke did not finish: %v", raceCtx.Err())
		}

		var members int
		if err := store.pool.QueryRow(raceCtx,
			`SELECT count(*) FROM trip_members
			 WHERE trip_id = $1 AND user_id = $2`,
			project.ID, racingUser.ID,
		).Scan(&members); err != nil {
			t.Fatal(err)
		}

		switch {
		case result.err == nil:
			if result.tripID != project.ID || members != 1 {
				t.Fatal("successful acceptance did not persist membership")
			}
		case errors.Is(result.err, fault.NotFound):
			if result.tripID != "" || members != 0 {
				t.Fatal("rejected acceptance returned a trip or added membership")
			}
		default:
			t.Fatalf("unexpected acceptance error: %v", result.err)
		}

		if _, err := invitations.Preview(raceCtx, invite.Token); !errors.Is(err, fault.NotFound) {
			t.Fatalf("revoked invitation still permits preview: %v", err)
		}
		if _, err := invitations.Accept(
			raceCtx, racingUser.ID, invite.Token,
		); !errors.Is(err, fault.NotFound) {
			t.Fatalf("revoked invitation still permits acceptance: %v", err)
		}
	})
}
