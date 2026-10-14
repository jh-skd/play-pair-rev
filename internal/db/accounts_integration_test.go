//go:build integration

package db

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func migratedStore(t *testing.T) (*Store, string) {
	t.Helper()
	ctx, url, _ := testDatabase(t)
	if err := Migrate(ctx, url, "up", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, url
}

func TestAccountsAndTripsIntegration(t *testing.T) {
	s, _ := migratedStore(t)
	ctx := t.Context()
	users, err := user.New(s)
	if err != nil {
		t.Fatal(err)
	}
	u, err := users.Register(ctx, "user@example.com", "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.Register(ctx, "USER@example.com", "long-secret-password"); !errors.Is(err, fault.Conflict) {
		t.Fatalf("duplicate email: %v", err)
	}
	session, err := users.Login(ctx, u.Email, "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.Authenticate(ctx, session.Token); err != nil {
		t.Fatal(err)
	}
	if err := users.Logout(ctx, session.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Authenticate(ctx, session.Token); !errors.Is(err, fault.Unauthenticated) {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, []byte("expired"), u.ID, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, []byte("expired"), time.Now()); !errors.Is(err, fault.Unauthenticated) {
		t.Fatal(err)
	}
	trips := trip.New(s)
	for _, idea := range []string{"想寒假出去玩", "想去日本，时间待定", "想寒假去日本"} {
		p, err := trips.Create(ctx, u.ID, idea)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := trips.Get(ctx, "other", p.ID); !errors.Is(err, fault.NotFound) {
			t.Fatal(err)
		}
		updated, err := trips.UpdateIdea(ctx, u.ID, p.ID, p.Revision, "想春天去日本")
		if err != nil || updated.Revision != p.Revision+1 {
			t.Fatalf("update %v %v", updated, err)
		}
		if _, err := trips.UpdateIdea(ctx, u.ID, p.ID, p.Revision, "stale"); !errors.Is(err, fault.Conflict) {
			t.Fatal(err)
		}
	}
	list, err := trips.List(ctx, u.ID, 2, 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %v %v", list, err)
	}
}
