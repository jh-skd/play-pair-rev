package collaboration

import (
	"context"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
)

type Preview struct {
	TripID  string
	Idea    string
	Version planning.Version
}

// PreviewState includes validity information for business-layer checks.
type PreviewState struct {
	Preview   Preview
	ExpiresAt time.Time
	RevokedAt *time.Time
}

func invitationAvailable(expiresAt time.Time, revokedAt *time.Time) error {
	if revokedAt != nil || !time.Now().UTC().Before(expiresAt) {
		return fault.NotFound
	}
	return nil
}

func (s *Service) Preview(ctx context.Context, token string) (Preview, error) {
	hash, err := tokenHash(token)
	if err != nil {
		return Preview{}, err
	}

	state, err := s.repo.GetInvitationPreview(ctx, hash)
	if err != nil {
		return Preview{}, err
	}
	if err := invitationAvailable(state.ExpiresAt, state.RevokedAt); err != nil {
		return Preview{}, err
	}
	return state.Preview, nil
}
