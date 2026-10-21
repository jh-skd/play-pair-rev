// Package registration owns one-time account admission codes.
package registration

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type State string

const (
	StateAvailable State = "available"
	StateConsumed  State = "consumed"
	StateRevoked   State = "revoked"
)

type Code struct {
	ID        string
	Hash      []byte
	Plaintext string
	State     State
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedBy    string
	UsedAt    time.Time
}

type Created struct {
	Code
	PlaintextHash []byte
}

type Repository interface {
	Create(context.Context, Code, []byte) error
	List(context.Context) ([]Code, error)
	Revoke(context.Context, string, time.Time) error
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

func (s *Service) Create(ctx context.Context, actor string, now time.Time) (Created, error) {
	if strings.TrimSpace(actor) == "" {
		return Created{}, fault.Invalid
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Created{}, err
	}
	plaintext := base64.RawURLEncoding.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(plaintext))
	codeID, err := id()
	if err != nil {
		return Created{}, err
	}
	code := Code{
		ID: codeID, State: StateAvailable, CreatedBy: actor, CreatedAt: now.UTC(),
		ExpiresAt: now.UTC().Add(7 * 24 * time.Hour),
	}
	if err := s.repo.Create(ctx, code, digest[:]); err != nil {
		return Created{}, err
	}
	code.Plaintext = plaintext
	return Created{Code: code, PlaintextHash: digest[:]}, nil
}

func (s *Service) List(ctx context.Context) ([]Code, error) {
	return s.repo.List(ctx)
}

func (s *Service) Revoke(ctx context.Context, id string, now time.Time) error {
	if strings.TrimSpace(id) == "" {
		return fault.Invalid
	}
	return s.repo.Revoke(ctx, id, now.UTC())
}

func id() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}
