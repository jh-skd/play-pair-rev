package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/jackc/pgx/v5"
)

var _ sharedplan.Repository = (*Store)(nil)

func (s *Store) GetSharedPlan(
	ctx context.Context, userID, tripID string,
) (sharedplan.State, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	defer rollback(tx)

	q := s.queries.WithTx(tx)
	project, err := q.GetSharedPlanTrip(ctx, sqlc.GetSharedPlanTripParams{
		ID:     tripID,
		UserID: userID,
	})
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}

	state, err := readSharedPlan(ctx, q, project.ID, project.Revision)
	if err != nil {
		return sharedplan.State{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	return state, nil
}

func (s *Store) GetSharedPlanRevision(
	ctx context.Context, userID, tripID string, revision int64,
) (sharedplan.State, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if _, err := q.GetSharedPlanTrip(ctx, sqlc.GetSharedPlanTripParams{
		ID: tripID, UserID: userID,
	}); err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	row, err := q.GetSharedPlanSnapshotByRevision(ctx, sqlc.GetSharedPlanSnapshotByRevisionParams{
		TripID: tripID, TargetRevision: revision,
	})
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	var stored storedVersion
	if err := json.Unmarshal(row.Payload, &stored); err != nil {
		return sharedplan.State{}, fmt.Errorf("decode shared plan revision %d: %w", revision, err)
	}
	state := sharedplan.State{
		TripID: tripID, Revision: row.Revision, Plan: stored.Draft,
		Confirmed: stored.Confirmed, EditorID: row.EditorID, UpdatedAt: row.CreatedAt.Time,
	}
	if err := tx.Commit(ctx); err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	return state, nil
}

func readSharedPlan(
	ctx context.Context,
	q *sqlc.Queries,
	tripID string,
	revision int64,
) (sharedplan.State, error) {
	state := sharedplan.State{
		TripID:   tripID,
		Revision: revision,
	}

	var payload []byte
	latest, err := q.GetLatestSharedPlanRevision(ctx, tripID)
	switch {
	case err == nil:
		payload = latest.Payload
		state.EditorID = latest.EditorID
		state.UpdatedAt = latest.CreatedAt.Time

	case errors.Is(err, pgx.ErrNoRows):
		version, err := q.GetVersion(ctx, tripID)
		if err != nil {
			return sharedplan.State{}, databaseError(err)
		}
		payload = version.Payload
		state.EditorID = version.PublisherID
		state.UpdatedAt = version.PublishedAt.Time

	default:
		return sharedplan.State{}, databaseError(err)
	}

	var stored storedVersion
	if err := json.Unmarshal(payload, &stored); err != nil {
		return sharedplan.State{}, fmt.Errorf("decode shared plan: %w", err)
	}
	state.Plan = stored.Draft
	state.Confirmed = stored.Confirmed
	return state, nil
}

func (s *Store) ListSharedPlanHistory(
	ctx context.Context, userID, tripID string, limit int32, beforeRevision int64,
) ([]sharedplan.State, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, databaseError(err)
	}
	defer rollback(tx)

	q := s.queries.WithTx(tx)
	if _, err := q.GetSharedPlanTrip(ctx, sqlc.GetSharedPlanTripParams{
		ID: tripID, UserID: userID,
	}); err != nil {
		return nil, databaseError(err)
	}

	rows, err := q.ListSharedPlanHistory(ctx, sqlc.ListSharedPlanHistoryParams{
		TripID: tripID, PageLimit: limit, BeforeRevision: beforeRevision,
	})
	if err != nil {
		return nil, databaseError(err)
	}
	history := make([]sharedplan.State, 0, len(rows))
	for _, row := range rows {
		var stored storedVersion
		if err := json.Unmarshal(row.Payload, &stored); err != nil {
			return nil, fmt.Errorf("decode shared plan revision %d: %w", row.Revision, err)
		}
		history = append(history, sharedplan.State{
			TripID: tripID, Revision: row.Revision, Plan: stored.Draft,
			Confirmed: stored.Confirmed, EditorID: row.EditorID,
			UpdatedAt: row.CreatedAt.Time,
		})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, databaseError(err)
	}
	return history, nil
}

func (s *Store) MutateSharedPlan(
	ctx context.Context,
	userID, tripID string,
	revision int64,
	mutate func(*sharedplan.State, []plan.MemberRequirement) error,
) (sharedplan.State, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	defer rollback(tx)

	q := s.queries.WithTx(tx)
	project, err := q.LockSharedPlanTrip(ctx, sqlc.LockSharedPlanTripParams{
		ID:     tripID,
		UserID: userID,
	})
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	if project.Revision != revision {
		return sharedplan.State{}, fault.Conflict
	}

	requirementRows, err := q.ListActiveMemberRequirements(ctx, tripID)
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	requirements := make([]plan.MemberRequirement, 0, len(requirementRows))
	for _, row := range requirementRows {
		requirements = append(requirements, mapMemberRequirement(row))
	}

	state, err := readSharedPlan(ctx, q, project.ID, project.Revision)
	if err != nil {
		return sharedplan.State{}, err
	}
	if err := mutate(&state, requirements); err != nil {
		return sharedplan.State{}, err
	}

	payload, err := json.Marshal(storedVersion{
		Draft:     state.Plan,
		Confirmed: state.Confirmed,
	})
	if err != nil {
		return sharedplan.State{}, fmt.Errorf("encode shared plan: %w", err)
	}

	advanced, err := q.AdvanceSharedPlanRevision(
		ctx,
		sqlc.AdvanceSharedPlanRevisionParams{
			ID:       project.ID,
			Revision: project.Revision,
		},
	)
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}

	saved, err := q.CreateSharedPlanRevision(
		ctx,
		sqlc.CreateSharedPlanRevisionParams{
			TripID:   project.ID,
			Revision: advanced.Revision,
			Payload:  payload,
			EditorID: userID,
		},
	)
	if err != nil {
		return sharedplan.State{}, databaseError(err)
	}

	state.TripID = saved.TripID
	state.Revision = saved.Revision
	state.EditorID = saved.EditorID
	state.UpdatedAt = saved.CreatedAt.Time
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: project.ID, Kind: "shared_plan", ObjectID: fmt.Sprintf("%d", saved.Revision),
	}); err != nil {
		return sharedplan.State{}, databaseError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return sharedplan.State{}, databaseError(err)
	}
	return state, nil
}
