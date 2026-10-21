package registration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type memoryRepository struct {
	codes map[string]Code
	now   time.Time
}

func (r *memoryRepository) Create(_ context.Context, code Code, plaintextHash []byte) error {
	code.Hash = plaintextHash
	r.codes[string(plaintextHash)] = code
	return nil
}
func (r *memoryRepository) List(context.Context) ([]Code, error) {
	result := []Code{}
	for _, code := range r.codes {
		result = append(result, code)
	}
	return result, nil
}
func (r *memoryRepository) Revoke(_ context.Context, id string, now time.Time) error {
	for key, code := range r.codes {
		if code.ID == id {
			if code.State != StateAvailable || !now.Before(code.ExpiresAt) {
				return fault.Conflict
			}
			code.State = StateRevoked
			r.codes[key] = code
			return nil
		}
	}
	return fault.NotFound
}

func TestCreateReturnsPlaintextOnceAndStoresDigest(t *testing.T) {
	r := &memoryRepository{codes: map[string]Code{}, now: time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)}
	s, err := New(r)
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.Create(context.Background(), "operator", r.now)
	if err != nil || created.Plaintext == "" {
		t.Fatalf("create %#v %v", created, err)
	}
	if len(r.codes) != 1 || r.codes[string(created.PlaintextHash)].Plaintext != "" {
		t.Fatal("plaintext was persisted")
	}
	if got := r.codes[string(created.PlaintextHash)].ExpiresAt; !got.Equal(r.now.Add(7 * 24 * time.Hour)) {
		t.Fatalf("expiry = %v", got)
	}
	list, err := s.List(context.Background())
	if err != nil || len(list) != 1 || list[0].Plaintext != "" {
		t.Fatalf("list %#v %v", list, err)
	}
}

func TestRevokeOnlyAvailableUnexpiredCode(t *testing.T) {
	r := &memoryRepository{codes: map[string]Code{}, now: time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)}
	s, err := New(r)
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.Create(context.Background(), "operator", r.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(context.Background(), created.Code.ID, r.now); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(context.Background(), created.Code.ID, r.now); !errors.Is(err, fault.Conflict) {
		t.Fatalf("repeat revoke: %v", err)
	}
}
