package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func databaseError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fault.NotFound
	}
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) && pgerr.Code == "23505" {
		return fault.Conflict
	}
	return fmt.Errorf("database operation: %w", err)
}

func (s *Store) CreateUser(ctx context.Context, id, email string, hash []byte) (user.User, error) {
	r, err := s.queries.CreateUser(ctx, sqlc.CreateUserParams{ID: id, Email: email, PasswordHash: hash})
	return user.User{ID: r.ID, Email: r.Email, Role: user.RoleMember, CreatedAt: r.CreatedAt.Time}, databaseError(err)
}

func (s *Store) FindAccount(ctx context.Context, email string) (user.Account, error) {
	r, err := s.queries.FindAccount(ctx, email)
	return user.Account{User: user.User{ID: r.ID, Email: r.Email, Role: user.Role(r.Role), CreatedAt: r.CreatedAt.Time}, PasswordHash: r.PasswordHash}, databaseError(err)
}

func (s *Store) CreateSession(ctx context.Context, hash []byte, id string, expires time.Time) error {
	return databaseError(s.queries.CreateSession(ctx, sqlc.CreateSessionParams{TokenHash: hash, UserID: id, ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true}}))
}

func (s *Store) SessionUser(ctx context.Context, hash []byte, now time.Time) (user.User, error) {
	r, err := s.queries.SessionUser(ctx, sqlc.SessionUserParams{TokenHash: hash, ExpiresAt: pgtype.Timestamptz{Time: now, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return user.User{}, fault.Unauthenticated
	}
	return user.User{ID: r.ID, Email: r.Email, Role: user.Role(r.Role), CreatedAt: r.CreatedAt.Time}, databaseError(err)
}

func (s *Store) DeleteSession(ctx context.Context, hash []byte) error {
	return databaseError(s.queries.DeleteSession(ctx, hash))
}

func (s *Store) CreateUserWithCode(ctx context.Context, id, email string, hash []byte, code string, now time.Time) (user.User, error) {
	return s.RegisterWithCode(ctx, id, email, hash, code, now)
}
