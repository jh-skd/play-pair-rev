// Package admin owns administrator provisioning and audit operations.
package admin

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type Event struct {
	ID          string
	ActorID     string
	ActorLabel  string
	Action      string
	Target      string
	BeforeValue map[string]string
	AfterValue  map[string]string
	CreatedAt   time.Time
}

type Repository interface {
	Promote(context.Context, string, string) (user.User, bool, error)
	Seed(context.Context, string, string, []byte, string) (user.User, error)
	AuditEvents(context.Context) ([]Event, error)
}

type Service struct {
	repo Repository
}

func New(repo Repository) (*Service, error) {
	if repo == nil {
		return nil, fault.Invalid
	}
	return &Service{repo: repo}, nil
}

func (s *Service) Promote(ctx context.Context, email, actorID string) (user.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || strings.TrimSpace(actorID) == "" {
		return user.User{}, fault.Invalid
	}
	u, _, err := s.repo.Promote(ctx, email, actorID)
	return u, err
}

func (s *Service) Seed(ctx context.Context, email, password, actorID string) (user.User, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return user.User{}, fault.Invalid
	}
	email, hash, err := user.PrepareCredentials(email, password)
	if err != nil {
		return user.User{}, err
	}
	return s.repo.Seed(ctx, rand.Text(), email, hash, actorID)
}

func (s *Service) Events(ctx context.Context) ([]Event, error) {
	return s.repo.AuditEvents(ctx)
}
