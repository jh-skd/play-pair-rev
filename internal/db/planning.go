package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type storedPlanning struct {
	Messages  []planning.Message `json:"messages"`
	Draft     *plan.Draft        `json:"draft"`
	Confirmed []string           `json:"confirmed_assumptions"`
}
type storedVersion struct {
	Draft     plan.Draft `json:"plan"`
	Confirmed []string   `json:"confirmed_assumptions"`
}

func encodePlanning(state planning.State) ([]byte, error) {
	return json.Marshal(storedPlanning{Messages: state.Messages, Draft: state.Draft, Confirmed: state.Confirmed})
}

func planningState(ctx context.Context, q *sqlc.Queries, row sqlc.Trip) (planning.State, error) {
	var stored storedPlanning
	if err := json.Unmarshal(row.PlanningState, &stored); err != nil {
		return planning.State{}, fmt.Errorf("decode planning state: %w", err)
	}
	state := planning.State{Revision: row.Revision, Messages: stored.Messages, Draft: stored.Draft, Confirmed: stored.Confirmed}
	version, err := q.GetVersion(ctx, row.ID)
	if err == nil {
		var saved storedVersion
		if err := json.Unmarshal(version.Payload, &saved); err != nil {
			return state, fmt.Errorf("decode version: %w", err)
		}
		state.Published = &planning.Version{Number: 1, Draft: saved.Draft, Confirmed: saved.Confirmed, PublisherID: version.PublisherID, PublishedAt: version.PublishedAt.Time}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return state, databaseError(err)
	}
	return state, nil
}
func (s *Store) GetPlanning(ctx context.Context, owner, id string) (string, planning.State, error) {
	// A single transaction gives readers a consistent trip/draft/version snapshot.
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return "", planning.State{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	row, err := q.GetTrip(ctx, sqlc.GetTripParams{OwnerID: owner, ID: id})
	if err != nil {
		return "", planning.State{}, databaseError(err)
	}
	state, err := planningState(ctx, q, row)
	if err != nil {
		return "", state, err
	}
	return row.Idea, state, databaseError(tx.Commit(ctx))
}
func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}
func (s *Store) MutatePlanning(ctx context.Context, owner, id string, revision int64, mutate func(*planning.State) error) (planning.State, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return planning.State{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	row, err := q.LockTrip(ctx, sqlc.LockTripParams{OwnerID: owner, ID: id})
	if err != nil {
		return planning.State{}, databaseError(err)
	}
	state, err := planningState(ctx, q, row)
	if err != nil {
		return state, err
	}
	if row.Revision != revision {
		return state, fault.Conflict
	}
	previouslyPublished := state.Published != nil
	if err := mutate(&state); err != nil {
		return state, err
	}
	if previouslyPublished {
		return state, fault.Conflict
	}
	version := state.Published
	state.Published = nil
	state.Problems = nil
	state.Revision = row.Revision + 1
	payload, err := encodePlanning(state)
	if err != nil {
		return state, fmt.Errorf("encode planning state: %w", err)
	}
	if _, err := q.SavePlanning(ctx, sqlc.SavePlanningParams{OwnerID: owner, ID: id, PlanningState: payload}); err != nil {
		return state, databaseError(err)
	}
	if version != nil {
		data, err := json.Marshal(storedVersion{Draft: version.Draft, Confirmed: version.Confirmed})
		if err != nil {
			return state, fmt.Errorf("encode version: %w", err)
		}
		saved, err := q.CreateVersion(ctx, sqlc.CreateVersionParams{TripID: id, PublisherID: owner, Payload: data, PublishedAt: pgtype.Timestamptz{Time: version.PublishedAt, Valid: true}})
		if err != nil {
			return state, databaseError(err)
		}
		// PostgreSQL timestamps have microsecond precision. Return the persisted value
		// so the initial response equals subsequent reads and idempotent publications.
		version.PublishedAt = saved.PublishedAt.Time
	}
	state.Published = version
	return state, databaseError(tx.Commit(ctx))
}
