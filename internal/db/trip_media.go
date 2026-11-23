package db

import (
	"context"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/tripimages"
	"github.com/Jason-skd/play-pair-rev/internal/tripplaces"
	"github.com/jackc/pgx/v5/pgtype"
)

func mapTripPlace(row sqlc.TripPlace) tripplaces.Place {
	return tripplaces.Place{
		TripID: row.TripID, SubjectKey: row.SubjectKey, Label: row.Label, Kind: row.Kind,
		Fingerprint: row.Fingerprint, City: row.City, CountryCode: row.CountryCode,
		PlaceID: row.PlaceID, Name: row.Name, Address: row.Address,
		Longitude: float64Pointer(row.Longitude), Latitude: float64Pointer(row.Latitude),
		Source: row.Source, Precision: row.Precision, ConfirmedBy: text(row.ConfirmedBy),
		ResolvedAt: row.ResolvedAt.Time,
	}
}

func float64Pointer(value pgtype.Float8) *float64 {
	if !value.Valid {
		return nil
	}
	result := value.Float64
	return &result
}

func float64Value(value *float64) pgtype.Float8 {
	if value == nil {
		return pgtype.Float8{}
	}
	return pgtype.Float8{Float64: *value, Valid: true}
}

func (s *Store) ListTripPlaces(ctx context.Context, tripID string) ([]tripplaces.Place, error) {
	rows, err := s.queries.ListTripPlaces(ctx, tripID)
	if err != nil {
		return nil, databaseError(err)
	}
	result := make([]tripplaces.Place, 0, len(rows))
	for _, row := range rows {
		result = append(result, mapTripPlace(row))
	}
	return result, nil
}

func (s *Store) GetTripPlace(ctx context.Context, tripID, subjectKey string) (tripplaces.Place, error) {
	row, err := s.queries.GetTripPlace(ctx, sqlc.GetTripPlaceParams{TripID: tripID, SubjectKey: subjectKey})
	return mapTripPlace(row), databaseError(err)
}

func (s *Store) UpsertTripPlace(ctx context.Context, place tripplaces.Place) (tripplaces.Place, error) {
	row, err := s.queries.UpsertTripPlace(ctx, sqlc.UpsertTripPlaceParams{
		TripID: place.TripID, SubjectKey: place.SubjectKey, Label: place.Label, Kind: place.Kind,
		Fingerprint: place.Fingerprint, City: place.City, CountryCode: place.CountryCode,
		PlaceID: place.PlaceID, Name: place.Name, Address: place.Address,
		Longitude: float64Value(place.Longitude), Latitude: float64Value(place.Latitude),
		Source: place.Source, Precision: place.Precision, ConfirmedBy: textValue(place.ConfirmedBy),
	})
	return mapTripPlace(row), databaseError(err)
}

func mapTripImage(row sqlc.TripImage) tripimages.Image {
	image := tripimages.Image{
		TripID: row.TripID, SubjectKey: row.SubjectKey, PublicID: row.PublicID, Kind: row.Kind,
		Fingerprint: row.Fingerprint, Provider: row.Provider, Image: row.Image,
		ContentType: row.ContentType, UpstreamURL: row.UpstreamUrl, DirectURL: row.DirectUrl,
		SourcePageURL: row.SourcePageUrl, Author: row.Author, License: row.License,
		LicenseURL: row.LicenseUrl, Title: row.Title, Width: int(row.Width), Height: int(row.Height),
		Verified: row.Verified, MatchKind: row.MatchKind, QueryText: row.QueryText,
		QueryCity: row.QueryCity, CreatedBy: text(row.CreatedBy),
	}
	if row.InvalidatedAt.Valid {
		value := row.InvalidatedAt.Time
		image.InvalidatedAt = &value
	}
	return image
}

func (s *Store) ListTripImages(ctx context.Context, tripID string) ([]tripimages.Image, error) {
	rows, err := s.queries.ListTripImages(ctx, tripID)
	if err != nil {
		return nil, databaseError(err)
	}
	result := make([]tripimages.Image, 0, len(rows))
	for _, row := range rows {
		result = append(result, mapTripImage(row))
	}
	return result, nil
}

func (s *Store) GetTripImage(ctx context.Context, tripID, subjectKey string) (tripimages.Image, error) {
	row, err := s.queries.GetTripImage(ctx, sqlc.GetTripImageParams{TripID: tripID, SubjectKey: subjectKey})
	return mapTripImage(row), databaseError(err)
}

func (s *Store) GetTripImageByPublicID(ctx context.Context, publicID string) (tripimages.Image, error) {
	row, err := s.queries.GetTripImageByPublicID(ctx, publicID)
	return mapTripImage(row), databaseError(err)
}

func (s *Store) UpsertTripImage(ctx context.Context, image tripimages.Image) (tripimages.Image, error) {
	row, err := s.queries.UpsertTripImage(ctx, sqlc.UpsertTripImageParams{
		TripID: image.TripID, SubjectKey: image.SubjectKey, PublicID: image.PublicID, Kind: image.Kind,
		Fingerprint: image.Fingerprint, Provider: image.Provider, Image: image.Image,
		ContentType: image.ContentType, UpstreamUrl: image.UpstreamURL, DirectUrl: image.DirectURL,
		SourcePageUrl: image.SourcePageURL, Author: image.Author, License: image.License,
		LicenseUrl: image.LicenseURL, Title: image.Title, Width: int32(image.Width), Height: int32(image.Height),
		Verified: image.Verified, MatchKind: image.MatchKind, QueryText: image.QueryText,
		QueryCity: image.QueryCity, CreatedBy: textValue(image.CreatedBy),
	})
	return mapTripImage(row), databaseError(err)
}

func (s *Store) SetTripImageContent(ctx context.Context, publicID string, data []byte, contentType string) error {
	return databaseError(s.queries.SetTripImageContent(ctx, sqlc.SetTripImageContentParams{
		PublicID: publicID, Image: data, ContentType: contentType,
	}))
}

func (s *Store) DeleteTripImage(ctx context.Context, tripID, subjectKey string) error {
	return databaseError(s.queries.DeleteTripImage(ctx, sqlc.DeleteTripImageParams{TripID: tripID, SubjectKey: subjectKey}))
}

func textValue(value string) pgtype.Text {
	if value == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: value, Valid: true}
}
