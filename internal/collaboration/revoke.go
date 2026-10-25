package collaboration

import (
	"context"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func (s *Service) Revoke(
	ctx context.Context,
	owner, tripID, invitationID string,
) error {
	if owner == "" {
		return fault.Unauthenticated
	}
	if tripID == "" || invitationID == "" {
		return fault.Invalid
	}
	return s.repo.RevokeInvitation(
		ctx, owner, tripID, invitationID, time.Now().UTC(),
	)
}
