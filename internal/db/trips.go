package db

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/jackc/pgx/v5/pgtype"
)

func text(value pgtype.Text) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func mapCover(r sqlc.TripCover) trip.Cover {
	return trip.Cover{
		TripID: r.TripID, PublicID: r.PublicID, Image: r.Image, ContentType: r.ContentType,
		SourceType: trip.CoverSource(r.SourceType), SourceName: r.SourceName, SourceURL: r.SourceUrl,
		Author: r.Author, UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt.Time,
	}
}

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
) ([]trip.Summary, error) {
	rows, err := s.queries.ListTrips(ctx, sqlc.ListTripsParams{
		UserID:     userID,
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, databaseError(err)
	}

	result := make([]trip.Summary, 0, len(rows))
	for _, row := range rows {
		var destinations []string
		if len(row.Destinations) > 0 {
			if err := json.Unmarshal(row.Destinations, &destinations); err != nil {
				return nil, err
			}
		}
		result = append(result, trip.Summary{
			Trip:              mapTrip(sqlc.Trip{ID: row.ID, OwnerID: row.OwnerID, Idea: row.Idea, Revision: row.Revision, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}),
			Pinned:            row.Pinned,
			Status:            row.Status,
			Title:             row.Title,
			Destinations:      destinations,
			StartDate:         row.StartDate,
			EndDate:           row.EndDate,
			CoverPublicID:     text(row.CoverPublicID),
			CoverSource:       text(row.CoverSourceType),
			CoverName:         text(row.CoverSourceName),
			CoverURL:          text(row.CoverSourceUrl),
			CoverAuthor:       text(row.CoverAuthor),
			AutoCoverPublicID: text(row.AutoCoverPublicID),
			AutoCoverPageURL:  text(row.AutoCoverSourcePage),
			AutoCoverAuthor:   text(row.AutoCoverAuthor),
			AutoCoverLicense:  text(row.AutoCoverLicense),
			AutoCoverProvider: text(row.AutoCoverProvider),
		})
	}
	return result, nil
}

func (s *Store) PinTrip(ctx context.Context, userID, id string) error {
	return databaseError(s.queries.PinTrip(ctx, sqlc.PinTripParams{UserID: userID, TripID: id}))
}

func (s *Store) UnpinTrip(ctx context.Context, userID, id string) error {
	return databaseError(s.queries.UnpinTrip(ctx, sqlc.UnpinTripParams{UserID: userID, TripID: id}))
}

func (s *Store) DeleteTrip(ctx context.Context, userID, id string) error {
	rows, err := s.queries.DeleteTrip(ctx, sqlc.DeleteTripParams{ID: id, OwnerID: userID})
	if err != nil {
		return databaseError(err)
	}
	if rows == 0 {
		return fault.NotFound
	}
	return nil
}

func (s *Store) LeaveTrip(ctx context.Context, userID, id string) error {
	rows, err := s.queries.LeaveTrip(ctx, sqlc.LeaveTripParams{TripID: id, UserID: userID})
	if err != nil {
		return databaseError(err)
	}
	if rows == 0 {
		return fault.NotFound
	}
	return nil
}

func (s *Store) GetTripCover(ctx context.Context, tripID string) (trip.Cover, error) {
	row, err := s.queries.GetTripCover(ctx, tripID)
	return mapCover(row), databaseError(err)
}

func (s *Store) GetTripCoverByPublicID(ctx context.Context, publicID string) (trip.Cover, error) {
	row, err := s.queries.GetTripCoverByPublicID(ctx, publicID)
	return mapCover(row), databaseError(err)
}

func (s *Store) UpsertTripCover(ctx context.Context, cover trip.Cover) (trip.Cover, error) {
	row, err := s.queries.UpsertTripCover(ctx, sqlc.UpsertTripCoverParams{
		TripID: cover.TripID, PublicID: cover.PublicID, Image: cover.Image, ContentType: cover.ContentType,
		SourceType: string(cover.SourceType), SourceName: cover.SourceName, SourceUrl: cover.SourceURL,
		Author: cover.Author, UpdatedBy: cover.UpdatedBy,
	})
	return mapCover(row), databaseError(err)
}

func (s *Store) DeleteTripCover(ctx context.Context, tripID string) error {
	return databaseError(s.queries.DeleteTripCover(ctx, tripID))
}

func (s *Store) CoverEditAccess(ctx context.Context, tripID, userID string) (trip.CoverAccess, error) {
	row, err := s.queries.CoverEditAccess(ctx, sqlc.CoverEditAccessParams{ID: tripID, UserID: userID})
	if err != nil {
		return trip.CoverAccess{}, databaseError(err)
	}
	return trip.CoverAccess{IsOwner: row.IsOwner, Published: row.Published}, nil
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
