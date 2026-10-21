package db

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) Config(ctx context.Context) (usage.Config, error) {
	row, err := s.queries.GetAIConfig(ctx)
	if err != nil {
		return usage.Config{}, databaseError(err)
	}
	return usageConfig(row), nil
}

func usageConfig(row sqlc.AiConfig) usage.Config {
	return usage.Config{AIEnabled: row.AiEnabled, AccountDaily: int(row.AccountDaily), GlobalDaily: int(row.GlobalDaily), ModelCalls: int(row.ModelCalls), SearchCalls: int(row.SearchCalls), PoWMode: row.PowMode, PoWDifficultyBits: int(row.PowDifficultyBits)}
}

func (s *Store) UpdateConfig(ctx context.Context, actor string, cfg usage.Config) (usage.Config, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return usage.Config{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	old, err := q.FindAIConfigForUpdate(ctx)
	if err != nil {
		return usage.Config{}, databaseError(err)
	}
	row, err := q.UpdateAIConfig(ctx, sqlc.UpdateAIConfigParams{
		AiEnabled: cfg.AIEnabled, AccountDaily: int32(cfg.AccountDaily), GlobalDaily: int32(cfg.GlobalDaily),
		ModelCalls: int32(cfg.ModelCalls), SearchCalls: int32(cfg.SearchCalls), PowMode: cfg.PoWMode,
		PowDifficultyBits: int32(cfg.PoWDifficultyBits), UpdatedBy: pgtype.Text{String: actor, Valid: actor != ""},
	})
	if err != nil {
		return usage.Config{}, databaseError(err)
	}
	before, _ := json.Marshal(map[string]string{
		"ai_enabled": fmt.Sprint(old.AiEnabled), "account_daily": fmt.Sprint(old.AccountDaily),
		"global_daily": fmt.Sprint(old.GlobalDaily), "model_calls": fmt.Sprint(old.ModelCalls), "search_calls": fmt.Sprint(old.SearchCalls),
	})
	after, _ := json.Marshal(map[string]string{
		"ai_enabled": fmt.Sprint(row.AiEnabled), "account_daily": fmt.Sprint(row.AccountDaily),
		"global_daily": fmt.Sprint(row.GlobalDaily), "model_calls": fmt.Sprint(row.ModelCalls), "search_calls": fmt.Sprint(row.SearchCalls),
	})
	eventID, err := auditID()
	if err != nil {
		return usage.Config{}, err
	}
	if err := q.CreateAuditEvent(ctx, sqlc.CreateAuditEventParams{ID: eventID, ActorID: pgtype.Text{String: actor, Valid: true}, ActorLabel: actor, Action: "update_ai_config", Target: "global", BeforeValue: before, AfterValue: after}); err != nil {
		return usage.Config{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return usage.Config{}, databaseError(err)
	}
	return usage.Config{AIEnabled: row.AiEnabled, AccountDaily: int(row.AccountDaily), GlobalDaily: int(row.GlobalDaily), ModelCalls: int(row.ModelCalls), SearchCalls: int(row.SearchCalls), PoWMode: row.PowMode, PoWDifficultyBits: int(row.PowDifficultyBits)}, nil
}

func (s *Store) Reserve(ctx context.Context, owner string, now time.Time) (usage.Reservation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return usage.Reservation{}, fmt.Errorf("begin AI quota reservation: %w", err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	cfgRow, err := q.LockAIConfig(ctx)
	if err != nil {
		return usage.Reservation{}, databaseError(err)
	}
	cfg := usage.Config{AIEnabled: cfgRow.AiEnabled, AccountDaily: int(cfgRow.AccountDaily), GlobalDaily: int(cfgRow.GlobalDaily), ModelCalls: int(cfgRow.ModelCalls), SearchCalls: int(cfgRow.SearchCalls), PoWMode: cfgRow.PowMode, PoWDifficultyBits: int(cfgRow.PowDifficultyBits)}
	if !cfg.AIEnabled {
		return usage.Reservation{}, fault.Disabled
	}
	date := now.In(shanghai).Format("2006-01-02")
	day := pgtype.Date{Time: mustParseDate(date), Valid: true}
	accountUsed, err := q.LockOwnerUsage(ctx, sqlc.LockOwnerUsageParams{UsageDate: day, OwnerID: pgtype.Text{String: owner, Valid: true}})
	if err != nil {
		return usage.Reservation{}, databaseError(err)
	}
	globalUsed, err := q.LockGlobalUsage(ctx, day)
	if err != nil {
		return usage.Reservation{}, databaseError(err)
	}
	if cfg.AccountDaily == 0 || cfg.GlobalDaily == 0 || int(accountUsed) >= cfg.AccountDaily || int(globalUsed) >= cfg.GlobalDaily {
		return usage.Reservation{}, fault.QuotaExceeded
	}
	id, err := reservationID()
	if err != nil {
		return usage.Reservation{}, err
	}
	if err := q.IncrementOwnerUsage(ctx, sqlc.IncrementOwnerUsageParams{UsageDate: day, OwnerID: pgtype.Text{String: owner, Valid: true}}); err != nil {
		return usage.Reservation{}, databaseError(err)
	}
	if err := q.IncrementGlobalUsage(ctx, day); err != nil {
		return usage.Reservation{}, databaseError(err)
	}
	if err := q.CreateAIReservation(ctx, sqlc.CreateAIReservationParams{ID: id, UsageDate: day, OwnerID: owner}); err != nil {
		return usage.Reservation{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return usage.Reservation{}, fmt.Errorf("commit AI quota reservation: %w", err)
	}
	return usage.Reservation{ID: id, Date: date, Config: cfg}, nil
}

func (s *Store) Release(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return databaseError(err)
	}
	defer rollback(tx)
	var owner string
	var day pgtype.Date
	if err := tx.QueryRow(ctx, `UPDATE ai_reservations SET state = 'released', released_at = now() WHERE id = $1 AND state = 'reserved' RETURNING owner_id, usage_date`, id).Scan(&owner, &day); err != nil {
		return databaseError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE ai_usage SET used = greatest(used - 1, 0) WHERE usage_date = $1 AND owner_id = $2`, day, owner); err != nil {
		return databaseError(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE ai_usage SET used = greatest(used - 1, 0) WHERE usage_date = $1 AND owner_id IS NULL`, day); err != nil {
		return databaseError(err)
	}
	return databaseError(tx.Commit(ctx))
}

var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

func mustParseDate(value string) time.Time {
	t, _ := time.Parse("2006-01-02", value)
	return t
}

func reservationID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate reservation ID: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}
