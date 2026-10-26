package collaboration

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type Invitation struct {
	ID        string
	TripID    string
	TokenHash []byte
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
}

type CreatedInvitation struct {
	Invitation Invitation
	Token      string
}

type InvitationTrip struct {
	Revision  int64
	Published bool
}

type Repository interface {
	// RevokeInvitation revokes an invitation belonging to the trip owner.
	// Repeated revocation preserves the original revocation time.
	RevokeInvitation(
		ctx context.Context,
		owner, tripID, invitationID string,
		revokedAt time.Time,
	) error
	// GetInvitationTrip returns the owner's trip state.
	// Missing trips and trips owned by another user return fault.NotFound.
	GetInvitationTrip(
		context.Context, string, string,
	) (InvitationTrip, error)

	// CreateInvitation locks the owner's trip and checks its revision before
	// inserting. A changed revision returns fault.Conflict.
	CreateInvitation(
		context.Context, Invitation, int64,
	) (Invitation, error)

	// AcceptInvitation locks the invitation, runs validate, and adds the
	// member in the same transaction. Repeated acceptance is idempotent.
	AcceptInvitation(
		ctx context.Context,
		userID string,
		hash []byte,
		validate func(Invitation) error) (string, error)
	GetInvitationPreview(
		context.Context, []byte) (PreviewState, error)
}

type Service struct {
	repo Repository
}

func New(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(
	ctx context.Context,
	owner, tripID string) (CreatedInvitation, error) {
	if owner == "" || tripID == "" {
		return CreatedInvitation{}, fault.Invalid
	}

	project, err := s.repo.GetInvitationTrip(ctx, owner, tripID)
	if err != nil {
		return CreatedInvitation{}, err
	}
	if !project.Published {
		return CreatedInvitation{}, fault.Conflict
	}

	token, hash, err := newToken()
	if err != nil {
		return CreatedInvitation{}, err
	}

	invitation := Invitation{
		ID:        rand.Text(),
		TripID:    tripID,
		TokenHash: hash,
		CreatedBy: owner,
		ExpiresAt: time.Now().UTC().Add(7 * 24 * time.Hour),
	}
	saved, err := s.repo.CreateInvitation(ctx, invitation, project.Revision)
	if err != nil {
		return CreatedInvitation{}, err
	}

	return CreatedInvitation{
		Invitation: saved,
		Token:      token,
	}, nil
}
