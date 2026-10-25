package collaboration

import (
	"context"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func (s *Service) Accept(ctx context.Context, userID, token string) (string, error) {
	if userID == "" {
		return "", fault.Unauthenticated
	}
	hash, err := tokenHash(token)
	if err != nil {
		return "", err
	}

	return s.repo.AcceptInvitation(ctx, userID, hash, func(invitation Invitation) error {
		return invitationAvailable(invitation.ExpiresAt, invitation.RevokedAt)
	})
}
