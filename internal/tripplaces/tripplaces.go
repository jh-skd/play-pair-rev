// Package tripplaces persists the map point chosen for each itinerary stop.
// Persistence is what makes the second map open cheap: only a stop whose label
// or context changed is looked up again.
package tripplaces

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/placelookup"
)

type Place struct {
	TripID      string
	SubjectKey  string
	Label       string
	Kind        string
	Fingerprint string
	City        string
	CountryCode string
	PlaceID     string
	Name        string
	Address     string
	Longitude   *float64
	Latitude    *float64
	Source      string
	Precision   string
	ConfirmedBy string
	ResolvedAt  time.Time
}

type Repository interface {
	ListTripPlaces(context.Context, string) ([]Place, error)
	GetTripPlace(context.Context, string, string) (Place, error)
	UpsertTripPlace(context.Context, Place) (Place, error)
}

type Resolver interface {
	Resolve(context.Context, placelookup.Subject) (placelookup.Point, error)
}

type Input struct {
	SubjectKey   string
	Label        string
	Kind         string
	City         string
	Country      string
	Fingerprint  string
	Destinations []string
	Anchors      []geo.Coordinate
	Force        bool
	Manual       *ManualPlace
}

// ManualPlace carries a user's explicit pin. A manual choice is never
// overwritten by automatic resolution for the same fingerprint.
type ManualPlace struct {
	ID          string
	Name        string
	Address     string
	Source      string
	CountryCode string
	Coordinate  geo.Coordinate
}

type Service struct {
	repo     Repository
	resolver Resolver
}

func New(repo Repository, resolver Resolver) *Service {
	return &Service{repo: repo, resolver: resolver}
}

func (s *Service) List(ctx context.Context, tripID string) ([]Place, error) {
	if strings.TrimSpace(tripID) == "" {
		return nil, fault.Invalid
	}
	return s.repo.ListTripPlaces(ctx, tripID)
}

func (s *Service) Resolve(ctx context.Context, actorID, tripID string, input Input) (Place, error) {
	if err := validate(tripID, input); err != nil {
		return Place{}, err
	}
	existing, err := s.repo.GetTripPlace(ctx, tripID, input.SubjectKey)
	staleUnresolved := err == nil && existing.Precision == "unresolved" &&
		time.Since(existing.ResolvedAt) > 10*time.Minute
	if err == nil && existing.Fingerprint == input.Fingerprint && !input.Force && !staleUnresolved {
		return existing, nil
	}
	if err != nil && !errors.Is(err, fault.NotFound) {
		return Place{}, err
	}
	if input.Manual != nil {
		place := Place{
			TripID: tripID, SubjectKey: input.SubjectKey, Label: input.Label, Kind: input.Kind,
			Fingerprint: input.Fingerprint, City: input.City, CountryCode: input.Manual.CountryCode,
			PlaceID: input.Manual.ID, Name: input.Manual.Name, Address: input.Manual.Address,
			Longitude: floatPointer(input.Manual.Coordinate.Longitude), Latitude: floatPointer(input.Manual.Coordinate.Latitude),
			Source: input.Manual.Source, Precision: string(placelookup.PrecisionExact), ConfirmedBy: actorID,
		}
		return s.repo.UpsertTripPlace(ctx, place)
	}
	point, err := s.resolver.Resolve(ctx, placelookup.Subject{
		Key: input.SubjectKey, Label: input.Label, Kind: placelookup.Kind(input.Kind),
		City: input.City, Country: input.Country, Destinations: input.Destinations, Anchors: input.Anchors,
	})
	if err != nil {
		return Place{}, err
	}
	place := Place{
		TripID: tripID, SubjectKey: input.SubjectKey, Label: input.Label, Kind: input.Kind,
		Fingerprint: input.Fingerprint, City: input.City, CountryCode: point.CountryCode,
		PlaceID: point.PlaceID, Name: point.Name, Address: point.Address,
		Source: point.Source, Precision: string(point.Precision),
	}
	if point.Coordinate != nil {
		place.Longitude = floatPointer(point.Coordinate.Longitude)
		place.Latitude = floatPointer(point.Coordinate.Latitude)
	}
	return s.repo.UpsertTripPlace(ctx, place)
}

func validate(tripID string, input Input) error {
	if strings.TrimSpace(tripID) == "" || !validKey(input.SubjectKey) || strings.TrimSpace(input.Label) == "" ||
		utf8.RuneCountInString(input.Label) > 200 || utf8.RuneCountInString(input.Fingerprint) > 200 ||
		utf8.RuneCountInString(input.City) > 80 || len(input.Destinations) > 12 {
		return fault.Invalid
	}
	switch placelookup.Kind(input.Kind) {
	case placelookup.KindPlace, placelookup.KindTransit, placelookup.KindGeneric:
	default:
		return fault.Invalid
	}
	if input.Country != "" && (len(input.Country) != 2 || !letters(input.Country)) {
		return fault.Invalid
	}
	for _, destination := range input.Destinations {
		if utf8.RuneCountInString(destination) > 80 {
			return fault.Invalid
		}
	}
	if len(input.Anchors) > 12 {
		return fault.Invalid
	}
	for _, anchor := range input.Anchors {
		if !anchor.ValidGlobal() {
			return fault.Invalid
		}
	}
	if input.Manual != nil {
		manual := input.Manual
		if strings.TrimSpace(manual.Name) == "" || utf8.RuneCountInString(manual.Name) > 200 ||
			utf8.RuneCountInString(manual.Address) > 500 || utf8.RuneCountInString(manual.ID) > 200 ||
			utf8.RuneCountInString(manual.Source) > 40 || !manual.Coordinate.ValidGlobal() {
			return fault.Invalid
		}
	}
	return nil
}

func validKey(value string) bool {
	if value == "" || len(value) > 80 {
		return false
	}
	for _, char := range value {
		if !unicode.IsLetter(char) && !unicode.IsDigit(char) && char != '-' && char != '_' {
			return false
		}
	}
	return true
}

func letters(value string) bool {
	for _, char := range value {
		if !unicode.IsLetter(char) {
			return false
		}
	}
	return true
}

func floatPointer(value float64) *float64 {
	return &value
}
