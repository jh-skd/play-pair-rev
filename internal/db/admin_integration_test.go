//go:build integration

package db

import (
	"errors"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func TestFirstAdministratorCanBeSeededOnEmptyDatabase(t *testing.T) {
	s, _ := migratedStore(t)
	ctx := t.Context()
	admins, err := admin.New(s)
	if err != nil {
		t.Fatal(err)
	}
	seeded, err := admins.Seed(ctx, " Admin@Example.com ", "long-secret-password", "bootstrap-operator")
	if err != nil || !seeded.IsAdmin() || seeded.Email != "admin@example.com" {
		t.Fatalf("seed administrator = %#v, %v", seeded, err)
	}
	users, err := user.New(s)
	if err != nil {
		t.Fatal(err)
	}
	session, err := users.Login(ctx, seeded.Email, "long-secret-password")
	if err != nil || !session.User.IsAdmin() {
		t.Fatalf("login seeded administrator = %#v, %v", session, err)
	}
	events, err := admins.Events(ctx)
	if err != nil || len(events) != 1 {
		t.Fatalf("seed audit events = %#v, %v", events, err)
	}
	event := events[0]
	if event.ActorLabel != "bootstrap-operator" || event.Action != "seed_admin" || event.Target != seeded.ID ||
		event.BeforeValue["role"] != "member" || event.AfterValue["role"] != "admin" {
		t.Fatalf("seed audit event = %#v", event)
	}
	var count int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&count); err != nil || count != 1 {
		t.Fatalf("seeded user count = %d, %v", count, err)
	}
	if _, err := admins.Seed(ctx, "second@example.com", "long-secret-password", "bootstrap-operator"); !errors.Is(err, fault.Conflict) {
		t.Fatalf("second seed error = %v", err)
	}
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&count); err != nil || count != 1 {
		t.Fatalf("user count after rejected second seed = %d, %v", count, err)
	}
}

func TestAdministratorPromotionPersistsAndAuditsOnce(t *testing.T) {
	s, url := migratedStore(t)
	ctx := t.Context()
	users, err := user.New(s)
	if err != nil {
		t.Fatal(err)
	}
	u, err := users.Register(ctx, "admin@example.com", "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != user.RoleMember {
		t.Fatalf("public registration role = %q", u.Role)
	}
	admins, err := admin.New(s)
	if err != nil {
		t.Fatal(err)
	}
	promoted, err := admins.Promote(ctx, u.Email, "bootstrap-operator")
	if err != nil || !promoted.IsAdmin() {
		t.Fatalf("promote %v %v", promoted, err)
	}
	if _, err := admins.Promote(ctx, u.Email, "bootstrap-operator"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	persisted, err := user.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	session, err := persisted.Login(ctx, u.Email, "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	authenticated, err := persisted.Authenticate(ctx, session.Token)
	if err != nil || !authenticated.IsAdmin() {
		t.Fatalf("authenticated role %v %v", authenticated, err)
	}
	events, err := reopened.AuditEvents(ctx)
	if err != nil || len(events) != 1 {
		t.Fatalf("audit events %v %v", events, err)
	}
	if events[0].ActorLabel != "bootstrap-operator" || events[0].BeforeValue["role"] != "member" || events[0].AfterValue["role"] != "admin" {
		t.Fatalf("audit event = %#v", events[0])
	}
}
