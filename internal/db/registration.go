package db

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) Create(ctx context.Context, code registration.Code, digest []byte) error {
	return databaseError(s.queries.CreateRegistrationCode(ctx, sqlc.CreateRegistrationCodeParams{
		ID: code.ID, CodeHash: digest, State: string(code.State), CreatedBy: code.CreatedBy,
		CreatedAt: pgTime(code.CreatedAt), ExpiresAt: pgTime(code.ExpiresAt),
	}))
}

func (s *Store) List(ctx context.Context) ([]registration.Code, error) {
	rows, err := s.queries.ListRegistrationCodes(ctx)
	if err != nil {
		return nil, databaseError(err)
	}
	codes := make([]registration.Code, 0, len(rows))
	for _, row := range rows {
		code := registration.Code{ID: row.ID, State: registration.State(row.State), CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time}
		if row.UsedBy.Valid {
			code.UsedBy = row.UsedBy.String
		}
		if row.UsedAt.Valid {
			code.UsedAt = row.UsedAt.Time
		}
		codes = append(codes, code)
	}
	return codes, nil
}

func (s *Store) Revoke(ctx context.Context, id string, now time.Time) error {
	n, err := s.queries.RevokeRegistrationCode(ctx, sqlc.RevokeRegistrationCodeParams{ID: id, ExpiresAt: pgTime(now)})
	if err != nil {
		return databaseError(err)
	}
	if n == 0 {
		return fault.Conflict
	}
	return nil
}

func (s *Store) RegisterWithCode(ctx context.Context, id, email string, hash []byte, code string, now time.Time) (user.User, error) {
	digest := sha256.Sum256([]byte(code))
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return user.User{}, fmt.Errorf("begin registration: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)
	r, err := q.CreateUser(ctx, sqlc.CreateUserParams{ID: id, Email: email, PasswordHash: hash})
	if err != nil {
		return user.User{}, databaseError(err)
	}
	codeID, err := q.ConsumeRegistrationCode(ctx, sqlc.ConsumeRegistrationCodeParams{
		CodeHash: digest[:], UsedBy: pgtype.Text{String: r.ID, Valid: true}, UsedAt: pgTime(now),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return user.User{}, fault.Invalid
		}
		return user.User{}, databaseError(err)
	}
	auditEventID, err := auditID()
	if err != nil {
		return user.User{}, err
	}
	before, _ := json.Marshal(map[string]string{"state": string(registration.StateAvailable)})
	after, _ := json.Marshal(map[string]string{"state": string(registration.StateConsumed), "used_by": r.ID})
	if err := q.CreateAuditEvent(ctx, sqlc.CreateAuditEventParams{
		ID: auditEventID, ActorLabel: r.ID, Action: "consume_registration_code", Target: codeID,
		BeforeValue: before, AfterValue: after,
	}); err != nil {
		return user.User{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return user.User{}, fmt.Errorf("commit registration: %w", err)
	}
	return user.User{ID: r.ID, Email: r.Email, Role: user.RoleMember, CreatedAt: r.CreatedAt.Time}, nil
}

func pgTime(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value, Valid: true}
}
