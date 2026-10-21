package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) CreateChallenge(ctx context.Context, challenge pow.Challenge, now time.Time) error {
	if err := s.TakeRateWindow(ctx, "pow_challenge", challenge.UserID, now, 30); err != nil {
		return err
	}
	user := pgtype.Text{String: challenge.UserID, Valid: challenge.UserID != ""}
	return databaseError(s.queries.CreatePoWChallenge(ctx, sqlc.CreatePoWChallengeParams{
		Nonce: challenge.Nonce, Purpose: string(challenge.Purpose), UserID: user,
		Difficulty: int32(challenge.Difficulty), CreatedAt: pgTime(now), ExpiresAt: pgTime(challenge.ExpiresAt),
	}))
}

func (s *Store) ConsumeChallenge(ctx context.Context, provided pow.Challenge, proof pow.Proof, purpose pow.Purpose, userID string, now time.Time) error {
	if err := s.TakeRateWindow(ctx, "pow_proof", userID, now, 60); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	row, err := q.LockPoWChallenge(ctx, proof.Nonce)
	if err != nil {
		return databaseError(err)
	}
	challenge := pow.Challenge{Nonce: row.Nonce, Purpose: pow.Purpose(row.Purpose), Difficulty: int(row.Difficulty), ExpiresAt: row.ExpiresAt.Time}
	if row.UserID.Valid {
		challenge.UserID = row.UserID.String
	}
	if row.ConsumedAt.Valid {
		return fault.Invalid
	}
	if err := pow.VerifyChallenge(challenge, proof, purpose, userID, now); err != nil {
		return err
	}
	n, err := q.ConsumePoWChallenge(ctx, sqlc.ConsumePoWChallengeParams{Nonce: proof.Nonce, ConsumedAt: pgTime(now)})
	if err != nil {
		return databaseError(err)
	}
	if n == 0 {
		return fault.Invalid
	}
	return databaseError(tx.Commit(ctx))
}

func (s *Store) TakeRateWindow(ctx context.Context, scope, subject string, now time.Time, limit int) error {
	if subject == "" {
		subject = "anonymous"
	}
	start := now.UTC().Truncate(time.Minute)
	row, err := s.queries.TakeRateWindow(ctx, sqlc.TakeRateWindowParams{Scope: scope, Subject: subject, WindowStart: pgTime(start)})
	if err != nil {
		return databaseError(err)
	}
	if int(row.Used) > limit {
		return fault.RateLimited
	}
	return nil
}

var _ = errors.Is
var _ = fmt.Sprintf
var _ = pgx.ErrNoRows

func (s *Store) Take(ctx context.Context, scope, subject string, now time.Time, limit int) error {
	return s.TakeRateWindow(ctx, scope, subject, now, limit)
}
