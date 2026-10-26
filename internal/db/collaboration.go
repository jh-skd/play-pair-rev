package db

import (
	"context"

	"encoding/json"
	"fmt"
	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/jackc/pgx/v5/pgtype"
	"time"
)

var _ collaboration.Repository = (*Store)(nil)

func (s *Store) GetInvitationTrip(
	ctx context.Context, owner, tripID string,
) (collaboration.InvitationTrip, error) {
	_, state, err := s.GetPlanning(ctx, owner, tripID)
	if err != nil {
		return collaboration.InvitationTrip{}, err
	}
	return collaboration.InvitationTrip{
		Revision:  state.Revision,
		Published: state.Published != nil,
	}, nil
}

func (s *Store) CreateInvitation(
	ctx context.Context,
	invitation collaboration.Invitation,
	revision int64,
) (collaboration.Invitation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return collaboration.Invitation{}, databaseError(err)
	}
	defer rollback(tx)

	q := s.queries.WithTx(tx)
	row, err := q.LockTrip(ctx, sqlc.LockTripParams{
		OwnerID: invitation.CreatedBy,
		ID:      invitation.TripID,
	})
	if err != nil {
		return collaboration.Invitation{}, databaseError(err)
	}
	if row.Revision != revision {
		return collaboration.Invitation{}, fault.Conflict
	}

	saved, err := q.CreateInvitation(ctx, sqlc.CreateInvitationParams{
		ID:        invitation.ID,
		TripID:    invitation.TripID,
		TokenHash: invitation.TokenHash,
		CreatedBy: invitation.CreatedBy,
		ExpiresAt: pgtype.Timestamptz{
			Time:  invitation.ExpiresAt,
			Valid: true,
		},
	})
	if err != nil {
		return collaboration.Invitation{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return collaboration.Invitation{}, databaseError(err)
	}

	return collaboration.Invitation{
		ID:        saved.ID,
		TripID:    saved.TripID,
		TokenHash: saved.TokenHash,
		CreatedBy: saved.CreatedBy,
		CreatedAt: saved.CreatedAt.Time,
		ExpiresAt: saved.ExpiresAt.Time,
	}, nil
}
func (s *Store) AcceptInvitation(
	ctx context.Context,
	userID string,
	hash []byte,
	validate func(collaboration.Invitation) error,
) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", databaseError(err)
	}
	defer rollback(tx)

	q := s.queries.WithTx(tx)
	row, err := q.LockInvitationByTokenHash(ctx, hash)
	if err != nil {
		return "", databaseError(err)
	}

	invitation := collaboration.Invitation{
		ID:        row.ID,
		TripID:    row.TripID,
		TokenHash: row.TokenHash,
		CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt.Time,
		ExpiresAt: row.ExpiresAt.Time,
	}
	if row.RevokedAt.Valid {
		revokedAt := row.RevokedAt.Time
		invitation.RevokedAt = &revokedAt
	}
	if err := validate(invitation); err != nil {
		return "", err
	}

	if err := q.AddTripMember(ctx, sqlc.AddTripMemberParams{
		TripID: row.TripID,
		UserID: userID,
	}); err != nil {
		return "", databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", databaseError(err)
	}
	return row.TripID, nil
}
func (s *Store) RevokeInvitation(
	ctx context.Context,
	owner, tripID, invitationID string,
	revokedAt time.Time,
) error {
	_, err := s.queries.RevokeInvitation(ctx, sqlc.RevokeInvitationParams{
		ID:        invitationID,
		TripID:    tripID,
		CreatedBy: owner,
		RevokedAt: pgtype.Timestamptz{
			Time:  revokedAt,
			Valid: true,
		},
	})
	return databaseError(err)
}
func (s *Store) GetInvitationPreview(
	ctx context.Context, hash []byte,
) (collaboration.PreviewState, error) {
	row, err := s.queries.GetInvitationPreviewByTokenHash(ctx, hash)
	if err != nil {
		return collaboration.PreviewState{}, databaseError(err)
	}

	var version storedVersion
	if err := json.Unmarshal(row.Payload, &version); err != nil {
		return collaboration.PreviewState{}, fmt.Errorf("decode invitation preview: %w", err)
	}

	state := collaboration.PreviewState{
		Preview: collaboration.Preview{
			TripID: row.TripID,
			Idea:   row.Idea,
			Version: planning.Version{
				Number:      1,
				Draft:       version.Draft,
				Confirmed:   version.Confirmed,
				PublisherID: row.PublisherID,
				PublishedAt: row.PublishedAt.Time,
			},
		},
		ExpiresAt: row.ExpiresAt.Time,
	}
	if row.RevokedAt.Valid {
		revokedAt := row.RevokedAt.Time
		state.RevokedAt = &revokedAt
	}
	return state, nil
}
