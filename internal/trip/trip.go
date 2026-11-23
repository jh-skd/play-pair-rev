// Package trip owns the initiator's outing project and initial idea.
package trip

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/url"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type Trip struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"owner_id"`
	Idea      string    `json:"idea"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Summary is the list projection used by the conversation rail and home cards.
type Summary struct {
	Trip
	Pinned        bool
	Status        string
	Title         string
	Destinations  []string
	StartDate     string
	EndDate       string
	CoverPublicID string
	CoverSource   string
	CoverName     string
	CoverURL      string
	CoverAuthor   string
	// AutoCover* is the persisted image binding for a trip without a
	// user-chosen cover, so the home grid needs no image lookup on refresh.
	AutoCoverPublicID string
	AutoCoverPageURL  string
	AutoCoverAuthor   string
	AutoCoverLicense  string
	AutoCoverProvider string
}

type CoverSource string

const (
	CoverSourceSelf       CoverSource = "self"
	CoverSourceThirdParty CoverSource = "third_party"
)

type Cover struct {
	TripID      string
	PublicID    string
	Image       []byte
	ContentType string
	SourceType  CoverSource
	SourceName  string
	SourceURL   string
	Author      string
	UpdatedBy   string
	UpdatedAt   time.Time
}

type CoverInput struct {
	ImageData   string
	ContentType string
	SourceType  CoverSource
	SourceName  string
	SourceURL   string
	Author      string
}

type CoverAccess struct {
	IsOwner   bool
	Published bool
}

type Removal string

const (
	RemovalTrip Removal = "trip"
	RemovalLeft Removal = "left"
)

type Repository interface {
	CreateTrip(context.Context, string, string, string) (Trip, error)
	GetTrip(context.Context, string, string) (Trip, error)
	ListTrips(context.Context, string, int32, int32) ([]Summary, error)
	UpdateIdea(context.Context, string, string, int64, string) (Trip, error)
	PinTrip(context.Context, string, string) error
	UnpinTrip(context.Context, string, string) error
	DeleteTrip(context.Context, string, string) error
	LeaveTrip(context.Context, string, string) error
	GetTripCover(context.Context, string) (Cover, error)
	GetTripCoverByPublicID(context.Context, string) (Cover, error)
	UpsertTripCover(context.Context, Cover) (Cover, error)
	DeleteTripCover(context.Context, string) error
	CoverEditAccess(context.Context, string, string) (CoverAccess, error)
}

type Service struct{ repo Repository }

func New(repo Repository) *Service { return &Service{repo: repo} }

func validIdea(idea string) bool { return strings.TrimSpace(idea) != "" && len(idea) <= 4000 }

func (s *Service) Create(ctx context.Context, owner, idea string) (Trip, error) {
	if !validIdea(idea) {
		return Trip{}, fault.Invalid
	}
	return s.repo.CreateTrip(ctx, rand.Text(), owner, strings.TrimSpace(idea))
}

func (s *Service) Get(ctx context.Context, owner, id string) (Trip, error) {
	return s.repo.GetTrip(ctx, owner, id)
}

func (s *Service) List(ctx context.Context, owner string, limit, offset int32) ([]Summary, error) {
	if limit < 1 || limit > 50 || offset < 0 || offset > 10000 {
		return nil, fault.Invalid
	}
	return s.repo.ListTrips(ctx, owner, limit, offset)
}

func (s *Service) Pin(ctx context.Context, user, id string) error {
	if id == "" {
		return fault.Invalid
	}
	if _, err := s.repo.GetTrip(ctx, user, id); err != nil {
		return err
	}
	return s.repo.PinTrip(ctx, user, id)
}

func (s *Service) Unpin(ctx context.Context, user, id string) error {
	if id == "" {
		return fault.Invalid
	}
	return s.repo.UnpinTrip(ctx, user, id)
}

func (s *Service) Remove(ctx context.Context, user, id string) (Removal, error) {
	if id == "" {
		return "", fault.Invalid
	}
	current, err := s.repo.GetTrip(ctx, user, id)
	if err != nil {
		return "", err
	}
	if current.OwnerID == user {
		if err := s.repo.DeleteTrip(ctx, user, id); err != nil {
			return "", err
		}
		return RemovalTrip, nil
	}
	if err := s.repo.LeaveTrip(ctx, user, id); err != nil {
		return "", err
	}
	return RemovalLeft, nil
}

func (s *Service) Cover(ctx context.Context, user, id string) (Cover, error) {
	if id == "" {
		return Cover{}, fault.Invalid
	}
	if _, err := s.repo.GetTrip(ctx, user, id); err != nil {
		return Cover{}, err
	}
	return s.repo.GetTripCover(ctx, id)
}

func (s *Service) CoverContent(ctx context.Context, publicID string) (Cover, error) {
	if publicID == "" || len(publicID) > 64 {
		return Cover{}, fault.NotFound
	}
	return s.repo.GetTripCoverByPublicID(ctx, publicID)
}

func (s *Service) SaveCover(ctx context.Context, user, id string, input CoverInput) (Cover, error) {
	if id == "" {
		return Cover{}, fault.Invalid
	}
	access, err := s.repo.CoverEditAccess(ctx, id, user)
	if err != nil {
		return Cover{}, err
	}
	if !access.IsOwner && !access.Published {
		return Cover{}, fault.Forbidden
	}
	image, contentType, sourceType, sourceName, sourceURL, author, err := validateCover(input)
	if err != nil {
		return Cover{}, err
	}
	publicID, err := randomID()
	if err != nil {
		return Cover{}, err
	}
	return s.repo.UpsertTripCover(ctx, Cover{
		TripID: id, PublicID: publicID, Image: image, ContentType: contentType,
		SourceType: sourceType, SourceName: sourceName, SourceURL: sourceURL, Author: author, UpdatedBy: user,
	})
}

func (s *Service) DeleteCover(ctx context.Context, user, id string) error {
	if id == "" {
		return fault.Invalid
	}
	access, err := s.repo.CoverEditAccess(ctx, id, user)
	if err != nil {
		return err
	}
	if !access.IsOwner && !access.Published {
		return fault.Forbidden
	}
	return s.repo.DeleteTripCover(ctx, id)
}

func validateCover(input CoverInput) ([]byte, string, CoverSource, string, string, string, error) {
	image, err := base64.StdEncoding.DecodeString(input.ImageData)
	if err != nil || len(image) == 0 || len(image) > 900_000 {
		return nil, "", "", "", "", "", fault.Invalid
	}
	contentType := strings.ToLower(strings.TrimSpace(input.ContentType))
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, "", "", "", "", "", fault.Invalid
	}
	sourceType := input.SourceType
	if sourceType == "" {
		sourceType = CoverSourceThirdParty
	}
	sourceName := strings.TrimSpace(input.SourceName)
	sourceURL := strings.TrimSpace(input.SourceURL)
	author := strings.TrimSpace(input.Author)
	if len([]rune(sourceName)) > 80 || len([]rune(author)) > 80 || len(sourceURL) > 500 {
		return nil, "", "", "", "", "", fault.Invalid
	}
	switch sourceType {
	case CoverSourceSelf:
		if sourceName == "" {
			sourceName = "本人拍摄"
		}
		if sourceURL != "" && !validHTTPURL(sourceURL) {
			return nil, "", "", "", "", "", fault.Invalid
		}
	case CoverSourceThirdParty:
		if sourceName == "" || !validHTTPURL(sourceURL) {
			return nil, "", "", "", "", "", fault.Invalid
		}
	default:
		return nil, "", "", "", "", "", fault.Invalid
	}
	return image, contentType, sourceType, sourceName, sourceURL, author, nil
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func randomID() (string, error) {
	return rand.Text(), nil
}

func (s *Service) UpdateIdea(ctx context.Context, owner, id string, revision int64, idea string) (Trip, error) {
	if revision < 1 || !validIdea(idea) {
		return Trip{}, fault.Invalid
	}
	return s.repo.UpdateIdea(ctx, owner, id, revision, strings.TrimSpace(idea))
}
