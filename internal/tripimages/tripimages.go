// Package tripimages binds a chosen image to a trip subject and keeps it
// stable. The binding stores image identity separately from the transport URL,
// so a refresh or a backend restart can re-serve the same picture.
package tripimages

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/media"
)

type Image struct {
	TripID        string
	SubjectKey    string
	PublicID      string
	Kind          string
	Fingerprint   string
	Provider      string
	Image         []byte
	ContentType   string
	UpstreamURL   string
	DirectURL     string
	SourcePageURL string
	Author        string
	License       string
	LicenseURL    string
	Title         string
	Width         int
	Height        int
	Verified      bool
	MatchKind     string
	QueryText     string
	QueryCity     string
	CreatedBy     string
	InvalidatedAt *time.Time
}

type Query struct {
	Text       string
	LocalQuery string
	City       string
}

type Input struct {
	SubjectKey  string
	Kind        string
	Fingerprint string
	Country     string
	Queries     []Query
}

// Localizer resolves a local-language name to the language indexed by stock
// providers. It is a hint for search text only, never image verification.
type Localizer interface {
	Localize(context.Context, string, string, string) (string, error)
}

type Repository interface {
	ListTripImages(context.Context, string) ([]Image, error)
	GetTripImage(context.Context, string, string) (Image, error)
	GetTripImageByPublicID(context.Context, string) (Image, error)
	UpsertTripImage(context.Context, Image) (Image, error)
	SetTripImageContent(context.Context, string, []byte, string) error
	DeleteTripImage(context.Context, string, string) error
}

type Media interface {
	Search(context.Context, media.Query) ([]media.Candidate, error)
	FetchBySource(context.Context, string, string) ([]byte, string, error)
}

type Service struct {
	repo      Repository
	media     Media
	localizer Localizer
}

func New(repo Repository, service Media) *Service {
	return &Service{repo: repo, media: service}
}

func (s *Service) SetLocalizer(localizer Localizer) {
	s.localizer = localizer
}

func (s *Service) List(ctx context.Context, tripID string) ([]Image, error) {
	if strings.TrimSpace(tripID) == "" {
		return nil, fault.Invalid
	}
	images, err := s.repo.ListTripImages(ctx, tripID)
	if err != nil {
		return nil, err
	}
	result := make([]Image, 0, len(images))
	for _, image := range images {
		if trusted(image) {
			result = append(result, image)
		}
	}
	return result, nil
}

func (s *Service) Get(ctx context.Context, tripID, subjectKey string) (Image, error) {
	if strings.TrimSpace(tripID) == "" || !validKey(subjectKey) {
		return Image{}, fault.Invalid
	}
	image, err := s.repo.GetTripImage(ctx, tripID, subjectKey)
	if err != nil {
		return Image{}, err
	}
	if image.InvalidatedAt != nil || !trusted(image) {
		return Image{}, fault.NotFound
	}
	return image, nil
}

// trusted rejects legacy keyword-matched stock photos stored for a specific
// attraction before verification became a requirement.
func trusted(image Image) bool {
	return image.Kind != string(media.KindPlace) || image.Verified
}

// Resolve returns the already-bound image when the subject fingerprint is
// unchanged. Otherwise it selects one candidate and persists its identity.
func (s *Service) Resolve(ctx context.Context, actorID, tripID string, input Input) (Image, error) {
	if err := validate(tripID, input); err != nil {
		return Image{}, err
	}
	existing, err := s.repo.GetTripImage(ctx, tripID, input.SubjectKey)
	if err == nil && !trusted(existing) {
		err = fault.NotFound
	}
	if err == nil && existing.Fingerprint == input.Fingerprint && existing.InvalidatedAt == nil {
		return existing, nil
	}
	if err != nil && !errors.Is(err, fault.NotFound) {
		return Image{}, err
	}
	kind := media.Kind(input.Kind)
	resolveCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	ctx = resolveCtx
	var selected *media.Candidate
	var selectedQuery Query
	var lastErr error
	responded := false
	for _, query := range input.Queries {
		if ctx.Err() != nil {
			break
		}
		text := strings.TrimSpace(query.Text)
		if text == "" {
			continue
		}
		localQuery := strings.TrimSpace(query.LocalQuery)
		if localQuery == "" && s.localizer != nil && hasHan(text) {
			localizeCtx, localizeCancel := context.WithTimeout(ctx, 3*time.Second)
			value, localizeErr := s.localizer.Localize(localizeCtx, text, strings.TrimSpace(query.City), input.Country)
			localizeCancel()
			if localizeErr == nil && value != "" && !hasHan(value) {
				localQuery = value
			}
		}
		searchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		candidates, searchErr := s.media.Search(searchCtx, media.Query{
			Text: text, Kind: kind, Limit: 1, City: strings.TrimSpace(query.City),
			LocalQuery: localQuery,
		})
		cancel()
		if searchErr != nil {
			lastErr = searchErr
			continue
		}
		responded = true
		if len(candidates) > 0 {
			selected = &candidates[0]
			selectedQuery = query
			break
		}
	}
	if selected == nil {
		if lastErr != nil || ctx.Err() != nil || !responded {
			// A provider outage is not a confirmed "no image"; do not let the
			// client negative-cache it as one.
			return Image{}, fault.Unavailable
		}
		if err == nil && existing.Fingerprint != input.Fingerprint {
			// The place changed and the new subject has no usable picture.
			// Drop the old binding instead of showing the previous place.
			_ = s.repo.DeleteTripImage(ctx, tripID, input.SubjectKey)
		}
		return Image{}, fault.NotFound
	}
	publicID, err := publicID()
	if err != nil {
		return Image{}, fault.Unavailable
	}
	image := Image{
		TripID: tripID, SubjectKey: input.SubjectKey, PublicID: publicID, Kind: input.Kind,
		Fingerprint: input.Fingerprint, Provider: selected.Source,
		UpstreamURL: selected.UpstreamURL, DirectURL: selected.DirectImageURL,
		SourcePageURL: selected.SourcePageURL, Author: selected.Author, License: selected.License,
		LicenseURL: selected.LicenseURL, Title: selected.Title, Width: selected.Width,
		Height: selected.Height, Verified: selected.Verified, MatchKind: string(selected.MatchKind),
		QueryText: selectedQuery.Text, QueryCity: selectedQuery.City, CreatedBy: actorID,
	}
	if selected.UpstreamURL != "" {
		// Store the bytes even when the provider exposes a direct URL: the
		// browser may not be able to reach that CDN while the server can.
		fetchCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
		data, contentType, fetchErr := s.media.FetchBySource(fetchCtx, selected.Source, selected.UpstreamURL)
		cancel()
		if fetchErr == nil {
			image.Image, image.ContentType = data, contentType
		}
	}
	return s.repo.UpsertTripImage(ctx, image)
}

// Content serves a bound image. Missing bytes are fetched again for the same
// identity; a transport failure never triggers a different selection.
func (s *Service) Content(ctx context.Context, id string) ([]byte, string, string, error) {
	if id == "" || len(id) > 64 {
		return nil, "", "", fault.NotFound
	}
	image, err := s.repo.GetTripImageByPublicID(ctx, id)
	if err != nil {
		return nil, "", "", err
	}
	if image.InvalidatedAt != nil {
		return nil, "", "", fault.NotFound
	}
	if len(image.Image) > 0 {
		return image.Image, image.ContentType, "", nil
	}
	if image.UpstreamURL != "" {
		fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		data, contentType, fetchErr := s.media.FetchBySource(fetchCtx, image.Provider, image.UpstreamURL)
		cancel()
		if fetchErr == nil {
			_ = s.repo.SetTripImageContent(ctx, image.PublicID, data, contentType)
			return data, contentType, "", nil
		}
	}
	if image.DirectURL != "" {
		return nil, "", image.DirectURL, nil
	}
	return nil, "", "", fault.NotFound
}

func validate(tripID string, input Input) error {
	if strings.TrimSpace(tripID) == "" || !validKey(input.SubjectKey) ||
		utf8.RuneCountInString(input.Fingerprint) > 200 || len(input.Queries) == 0 || len(input.Queries) > 8 {
		return fault.Invalid
	}
	if input.Country != "" && (len(input.Country) != 2 || !letters(input.Country)) {
		return fault.Invalid
	}
	switch media.Kind(input.Kind) {
	case media.KindPlace, media.KindDestination:
	default:
		return fault.Invalid
	}
	for _, query := range input.Queries {
		if strings.TrimSpace(query.Text) == "" || utf8.RuneCountInString(query.Text) > 80 ||
			utf8.RuneCountInString(query.City) > 80 || utf8.RuneCountInString(query.LocalQuery) > 80 {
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

func publicID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

func letters(value string) bool {
	for _, char := range value {
		if !unicode.IsLetter(char) {
			return false
		}
	}
	return true
}

func hasHan(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}
