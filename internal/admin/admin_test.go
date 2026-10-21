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
func (r *memoryRepository) AuditEvents(context.Context) ([]Event, error) {
	return r.events, nil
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
