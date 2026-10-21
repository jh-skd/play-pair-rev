//go:build integration

package db

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func usageUser(t *testing.T, s *Store, email string) user.User {
	t.Helper()
	users, err := user.New(s)
	if err != nil {
		t.Fatal(err)
	}
	u, err := users.Register(t.Context(), email, "long-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestAIQuotaIsAtomicAndDurable(t *testing.T) {
	s, url := migratedStore(t)
	ctx := t.Context()
	u := usageUser(t, s, "quota@example.com")
	service, err := usage.New(s)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := service.Config(ctx)
	if err != nil || cfg.AccountDaily != 5 || cfg.GlobalDaily != 50 || !cfg.AIEnabled || cfg.ModelCalls != 4 || cfg.SearchCalls != 3 {
		t.Fatalf("defaults %+v %v", cfg, err)
	}
	cfg.AccountDaily = 2
	if _, err := service.UpdateConfig(ctx, u.ID, cfg); err != nil {
		t.Fatal(err)
	}
	events, err := s.AuditEvents(ctx)
	if err != nil || len(events) != 1 || events[0].Action != "update_ai_config" || events[0].BeforeValue["account_daily"] != "5" || events[0].AfterValue["account_daily"] != "2" {
		t.Fatalf("config audit %#v %v", events, err)
	}
	now := time.Date(2026, 10, 21, 16, 30, 0, 0, time.UTC) // Asia/Shanghai Oct 22.
	var wg sync.WaitGroup
	results := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := service.Reserve(ctx, u.ID, now)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, fault.QuotaExceeded) {
			t.Fatalf("reserve: %v", err)
		}
	}
	if successes != 2 {
		t.Fatalf("successes = %d; want 2", successes)
	}
	s.Close()
	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	persisted, err := usage.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := persisted.Reserve(ctx, u.ID, now); !errors.Is(err, fault.QuotaExceeded) {
		t.Fatalf("persisted limit: %v", err)
	}
}

func TestAIQuotaZeroSwitchAndRelease(t *testing.T) {
	s, _ := migratedStore(t)
	ctx := t.Context()
	u := usageUser(t, s, "zero@example.com")
	service, err := usage.New(s)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := service.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AccountDaily = 0
	if _, err := service.UpdateConfig(ctx, u.ID, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reserve(ctx, u.ID, time.Now()); !errors.Is(err, fault.QuotaExceeded) {
		t.Fatalf("zero quota: %v", err)
	}
	cfg.AccountDaily = 5
	cfg.AIEnabled = false
	if _, err := service.UpdateConfig(ctx, u.ID, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reserve(ctx, u.ID, time.Now()); !errors.Is(err, fault.Disabled) {
		t.Fatalf("disabled: %v", err)
	}
	cfg.AIEnabled = true
	if _, err := service.UpdateConfig(ctx, u.ID, cfg); err != nil {
		t.Fatal(err)
	}
	reservation, err := service.Reserve(ctx, u.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Release(ctx, reservation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reserve(ctx, u.ID, time.Now()); err != nil {
		t.Fatalf("released quota: %v", err)
	}
}

func TestAIReservationRemainsAfterProviderFailure(t *testing.T) {
	s, _ := migratedStore(t)
	ctx := t.Context()
	u := usageUser(t, s, "failure@example.com")
	service, err := usage.New(s)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := service.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AccountDaily = 1
	if _, err := service.UpdateConfig(ctx, u.ID, cfg); err != nil {
		t.Fatal(err)
	}
	reservation, err := service.Reserve(ctx, u.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if reservation.ID == "" {
		t.Fatal("empty reservation")
	}
	if _, err := service.Reserve(ctx, u.ID, time.Now()); !errors.Is(err, fault.QuotaExceeded) {
		t.Fatalf("provider failure must retain quota: %v", err)
	}
}
