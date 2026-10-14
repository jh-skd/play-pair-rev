// Package trip owns the initiator's outing project and initial idea.
package trip

import (
	"context"
	"crypto/rand"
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

type Repository interface {
	CreateTrip(context.Context, string, string, string) (Trip, error)
	GetTrip(context.Context, string, string) (Trip, error)
	ListTrips(context.Context, string, int32, int32) ([]Trip, error)
	UpdateIdea(context.Context, string, string, int64, string) (Trip, error)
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

func (s *Service) List(ctx context.Context, owner string, limit, offset int32) ([]Trip, error) {
	if limit < 1 || limit > 50 || offset < 0 || offset > 10000 {
		return nil, fault.Invalid
	}
	return s.repo.ListTrips(ctx, owner, limit, offset)
}

func (s *Service) UpdateIdea(ctx context.Context, owner, id string, revision int64, idea string) (Trip, error) {
	if revision < 1 || !validIdea(idea) {
		return Trip{}, fault.Invalid
	}
	return s.repo.UpdateIdea(ctx, owner, id, revision, strings.TrimSpace(idea))
}
