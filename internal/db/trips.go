package db

import (
	"context"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
)

func mapTrip(r sqlc.Trip) trip.Trip {
	return trip.Trip{ID: r.ID, OwnerID: r.OwnerID, Idea: r.Idea, Revision: r.Revision, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
}

func (s *Store) CreateTrip(ctx context.Context, id, owner, idea string) (trip.Trip, error) {
	r, err := s.queries.CreateTrip(ctx, sqlc.CreateTripParams{ID: id, OwnerID: owner, Idea: idea})
	return mapTrip(r), databaseError(err)
}

func (s *Store) GetTrip(
	ctx context.Context, userID, id string,
) (trip.Trip, error) {
	r, err := s.queries.GetAccessibleTrip(ctx, sqlc.GetAccessibleTripParams{
		UserID: userID,
		ID:     id,
	})
	return mapTrip(r), databaseError(err)
}

func (s *Store) ListTrips(
	ctx context.Context, userID string, limit, offset int32,
) ([]trip.Trip, error) {
	rows, err := s.queries.ListTrips(ctx, sqlc.ListTripsParams{
		UserID:     userID,
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, databaseError(err)
	}

	result := make([]trip.Trip, 0, len(rows))
	for _, row := range rows {
		result = append(result, mapTrip(row))
	}
	return result, nil
}

func (s *Store) UpdateIdea(ctx context.Context, owner, id string, revision int64, idea string) (trip.Trip, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return trip.Trip{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	row, err := q.LockTrip(ctx, sqlc.LockTripParams{OwnerID: owner, ID: id})
	if err != nil {
		return trip.Trip{}, databaseError(err)
	}
	state, err := planningState(ctx, q, row)
	if err != nil {
		return trip.Trip{}, err
	}
	if state.Published != nil || row.Revision != revision {
		return trip.Trip{}, fault.Conflict
	}
	// Old discussion describes the old idea; discard it together with draft approvals.
	payload, err := encodePlanning(planning.State{Messages: []planning.Message{}, Confirmed: []string{}})
	if err != nil {
		return trip.Trip{}, err
	}
	r, err := q.UpdateIdea(ctx, sqlc.UpdateIdeaParams{OwnerID: owner, ID: id, Revision: revision, Idea: idea, PlanningState: payload})
	if err != nil {
		return trip.Trip{}, databaseError(err)
	}
	return mapTrip(r), databaseError(tx.Commit(ctx))
}
