package collaboration

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type invitationRepository struct {
	project  InvitationTrip
	getErr   error
	saveErr  error
	saved    *Invitation
	revision int64
}

func (r *invitationRepository) GetInvitationTrip(
	context.Context, string, string,
) (InvitationTrip, error) {
	return r.project, r.getErr
}

func (r *invitationRepository) CreateInvitation(
	_ context.Context, invitation Invitation, revision int64,
) (Invitation, error) {
	r.saved = &invitation
	r.revision = revision
	if r.saveErr != nil {
		return Invitation{}, r.saveErr
	}
	invitation.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return invitation, nil
}

func TestCreateInvitation(t *testing.T) {
	repo := &invitationRepository{
		project: InvitationTrip{Revision: 5, Published: true},
	}
	before := time.Now().UTC()
	result, err := New(repo).Create(t.Context(), "owner", "trip")
	after := time.Now().UTC()
	if err != nil {
		t.Fatal(err)
	}

	saved := repo.saved
	if saved == nil {
		t.Fatal("invitation was not saved")
	}
	if saved.ID == "" || saved.TripID != "trip" || saved.CreatedBy != "owner" {
		t.Fatalf("unexpected invitation: %+v", saved)
	}
	if repo.revision != 5 {
		t.Fatalf("expected revision 5, got %d", repo.revision)
	}
	hash, err := tokenHash(result.Token)
	if err != nil || !bytes.Equal(hash, saved.TokenHash) {
		t.Fatal("returned token does not match saved hash")
	}
	if saved.ExpiresAt.Before(before.Add(7*24*time.Hour)) ||
		saved.ExpiresAt.After(after.Add(7*24*time.Hour)) {
		t.Fatal("expected a seven-day expiry")
	}
	if saved.RevokedAt != nil {
		t.Fatal("new invitation must not be revoked")
	}
	if result.Invitation.ID != saved.ID ||
		result.Invitation.CreatedAt.IsZero() {
		t.Fatal("expected the repository's saved invitation")
	}
}

func TestCreateInvitationFailures(t *testing.T) {
	dependencyErr := errors.New("repository unavailable")
	tests := []struct {
		name    string
		owner   string
		tripID  string
		project InvitationTrip
		getErr  error
		saveErr error
		want    error
		save    bool
	}{
		{
			name: "missing owner", tripID: "trip",
			want: fault.Invalid,
		},
		{
			name: "missing trip", owner: "owner",
			want: fault.Invalid,
		},
		{
			name: "trip unavailable", owner: "owner", tripID: "trip",
			getErr: fault.NotFound, want: fault.NotFound,
		},
		{
			name: "unpublished", owner: "owner", tripID: "trip",
			project: InvitationTrip{Revision: 1},
			want:    fault.Conflict,
		},
		{
			name: "revision changed", owner: "owner", tripID: "trip",
			project: InvitationTrip{Revision: 5, Published: true},
			saveErr: fault.Conflict, want: fault.Conflict, save: true,
		},
		{
			name: "save failed", owner: "owner", tripID: "trip",
			project: InvitationTrip{Revision: 5, Published: true},
			saveErr: dependencyErr, want: dependencyErr, save: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &invitationRepository{
				project: tt.project,
				getErr:  tt.getErr,
				saveErr: tt.saveErr,
			}
			result, err := New(repo).Create(t.Context(), tt.owner, tt.tripID)
			if !errors.Is(err, tt.want) {
				t.Fatalf("expected %v, got %v", tt.want, err)
			}
			if (repo.saved != nil) != tt.save {
				t.Fatal("unexpected save attempt")
			}
			if result.Token != "" || result.Invitation.ID != "" {
				t.Fatal("failed creation must not return an invitation")
			}
		})
	}
}
func (r *invitationRepository) AcceptInvitation(
	ctx context.Context,
	userID string,
	hash []byte,
	validate func(Invitation) error,
) (string, error) {
	return "", errors.New("unexpected AcceptInvitation call")
}
func (r *invitationRepository) RevokeInvitation(
	ctx context.Context,
	owner, tripID, invitationID string,
	revokedAt time.Time,
) error {
	return errors.New("unexpected RevokeInvitation call")
}
func (r *invitationRepository) GetInvitationPreview(
	ctx context.Context, hash []byte,
) (PreviewState, error) {
	return PreviewState{}, errors.New("unexpected GetInvitationPreview call")
}
