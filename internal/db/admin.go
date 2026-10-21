package db

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func (s *Store) Promote(ctx context.Context, email, actorID string) (user.User, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return user.User{}, false, fmt.Errorf("begin administrator promotion: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)
	row, err := q.FindUserByEmailForUpdate(ctx, email)
	if err != nil {
		return user.User{}, false, databaseError(err)
	}
	u := user.User{ID: row.ID, Email: row.Email, Role: user.Role(row.Role), CreatedAt: row.CreatedAt.Time}
	if u.Role == user.RoleAdmin {
		return u, false, databaseError(tx.Commit(ctx))
	}
	if err := q.UpdateUserRole(ctx, sqlc.UpdateUserRoleParams{ID: u.ID, Role: string(user.RoleAdmin)}); err != nil {
		return user.User{}, false, databaseError(err)
	}
	id, err := auditID()
	if err != nil {
		return user.User{}, false, err
	}
	before, _ := json.Marshal(map[string]string{"role": string(u.Role)})
	after, _ := json.Marshal(map[string]string{"role": string(user.RoleAdmin)})
	if err := q.CreateAuditEvent(ctx, sqlc.CreateAuditEventParams{
		ID: id, ActorLabel: actorID, Action: "promote_admin", Target: u.ID,
		BeforeValue: before, AfterValue: after,
	}); err != nil {
		return user.User{}, false, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return user.User{}, false, fmt.Errorf("commit administrator promotion: %w", err)
	}
	u.Role = user.RoleAdmin
	return u, true, nil
}

func (s *Store) AuditEvents(ctx context.Context) ([]admin.Event, error) {
	rows, err := s.queries.ListAuditEvents(ctx)
	if err != nil {
		return nil, databaseError(err)
	}
	events := make([]admin.Event, 0, len(rows))
	for _, row := range rows {
		event := admin.Event{ID: row.ID, ActorLabel: row.ActorLabel, Action: row.Action, Target: row.Target, CreatedAt: row.CreatedAt.Time}
		if err := json.Unmarshal(row.BeforeValue, &event.BeforeValue); err != nil {
			return nil, fmt.Errorf("decode audit before value: %w", err)
		}
		if err := json.Unmarshal(row.AfterValue, &event.AfterValue); err != nil {
			return nil, fmt.Errorf("decode audit after value: %w", err)
		}
		events = append(events, event)
	}
	return events, nil
}

func auditID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate audit ID: %w", err)
	}
	return fmt.Sprintf("%x", value), nil
}
