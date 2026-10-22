package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type memoryRepository struct {
	account user.Account
	events  []Event
}

func (r *memoryRepository) Promote(_ context.Context, email, actorID string) (user.User, bool, error) {
	if email != r.account.User.Email || actorID == "" {
		return user.User{}, false, fault.NotFound
	}
	if r.account.User.Role == user.RoleAdmin {
		return r.account.User, false, nil
	}
	r.account.User.Role = user.RoleAdmin
	r.events = append(r.events, Event{ActorID: actorID, Action: "promote_admin", Target: email})
	return r.account.User, true, nil
}
func (r *memoryRepository) Seed(_ context.Context, id, email string, hash []byte, actorID string) (user.User, error) {
	if r.account.User.ID != "" {
		return user.User{}, fault.Conflict
	}
	r.account = user.Account{
		User:         user.User{ID: id, Email: email, Role: user.RoleAdmin},
		PasswordHash: hash,
	}
	r.events = append(r.events, Event{ActorID: actorID, Action: "seed_admin", Target: id})
	return r.account.User, nil
}
func (r *memoryRepository) AuditEvents(context.Context) ([]Event, error) {
	return r.events, nil
}

func TestSeedCreatesFirstAdministrator(t *testing.T) {
	r := &memoryRepository{}
	s, err := New(r)
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.Seed(context.Background(), " Admin@Example.com ", "long-secret-password", "cli")
	if err != nil || !u.IsAdmin() || u.Email != "admin@example.com" {
		t.Fatalf("seed: %#v %v", u, err)
	}
	if string(r.account.PasswordHash) == "long-secret-password" || len(r.events) != 1 || r.events[0].Action != "seed_admin" {
		t.Fatalf("seeded account or audit = %#v %#v", r.account, r.events)
	}
	if _, err := s.Seed(context.Background(), "second@example.com", "long-secret-password", "cli"); !errors.Is(err, fault.Conflict) {
		t.Fatalf("second seed: %v", err)
	}
}

func TestPromoteIsIdempotentAndAudited(t *testing.T) {
	r := &memoryRepository{account: user.Account{User: user.User{ID: "target", Email: "target@example.com"}}}
	s, err := New(r)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	u, err := s.Promote(ctx, "target@example.com", "cli")
	if err != nil || u.Role != user.RoleAdmin {
		t.Fatalf("promote: %v %v", u, err)
	}
	if len(r.events) != 1 {
		t.Fatalf("events = %d; want 1", len(r.events))
	}
	if _, err := s.Promote(ctx, "target@example.com", "cli"); err != nil || len(r.events) != 1 {
		t.Fatalf("repeated promote changed audit: %v events=%d", err, len(r.events))
	}
	if _, err := s.Promote(ctx, "missing@example.com", "cli"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("missing account: %v", err)
	}
}

func TestPromoteRequiresActor(t *testing.T) {
	s, err := New(&memoryRepository{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Promote(context.Background(), "target@example.com", ""); !errors.Is(err, fault.Invalid) {
		t.Fatalf("empty actor: %v", err)
	}
}
