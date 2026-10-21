//go:build integration

package db

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func TestRegistrationCodeConsumesOnceAcrossConcurrentTransactions(t *testing.T) {
	s, url := migratedStore(t)
	ctx := t.Context()
	users, err := user.New(s)
	if err != nil {
		t.Fatal(err)
	}
	operator, err := users.Register(ctx, "operator@example.com", "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	service, err := registration.New(s)
	if err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(ctx, operator.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, email := range []string{"one@example.com", "two@example.com"} {
		wg.Add(1)
		go func(email string) {
			defer wg.Done()
			_, err := users.RegisterWithCode(ctx, email, "long-secret-password", created.Plaintext)
			errs <- err
		}(email)
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		} else if !errors.Is(err, fault.Conflict) && !errors.Is(err, fault.Invalid) {
			t.Fatalf("unexpected registration error: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful registrations = %d; want 1", successes)
	}
	list, err := service.List(ctx)
	if err != nil || len(list) != 1 || list[0].State != registration.StateConsumed || list[0].UsedBy == "" || list[0].UsedAt.IsZero() {
		t.Fatalf("codes %#v %v", list, err)
	}
	events, err := s.AuditEvents(ctx)
	if err != nil || len(events) != 1 || events[0].Action != "consume_registration_code" {
		t.Fatalf("audit events %#v %v", events, err)
	}
	s.Close()
	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	persisted, err := registration.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	list, err = persisted.List(ctx)
	if err != nil || len(list) != 1 || list[0].State != registration.StateConsumed {
		t.Fatalf("persisted codes %#v %v", list, err)
	}
}

func TestRegistrationCodeRevocationAndExpiryPersist(t *testing.T) {
	s, _ := migratedStore(t)
	ctx := t.Context()
	users, err := user.New(s)
	if err != nil {
		t.Fatal(err)
	}
	operator, err := users.Register(ctx, "revoker@example.com", "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	service, err := registration.New(s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	first, err := service.Create(ctx, operator.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Revoke(ctx, first.Code.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := service.Revoke(ctx, first.Code.ID, now); !errors.Is(err, fault.Conflict) {
		t.Fatalf("repeat revoke: %v", err)
	}
	second, err := service.Create(ctx, operator.ID, now.Add(-8*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.RegisterWithCode(ctx, "expired@example.com", "long-secret-password", second.Plaintext); !errors.Is(err, fault.Invalid) {
		t.Fatalf("expired registration: %v", err)
	}
}
