//go:build integration

package db

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
)

func solveProof(nonce string, bits int) string {
	for i := 0; ; i++ {
		solution := hex.EncodeToString([]byte{byte(i >> 24), byte(i >> 16), byte(i >> 8), byte(i)})
		sum := sha256.Sum256([]byte(nonce + solution))
		zeros := 0
		for _, b := range sum[:] {
			done := false
			for bit := 7; bit >= 0; bit-- {
				if b&(1<<bit) == 0 {
					zeros++
				} else {
					done = true
					break
				}
			}
			if done {
				break
			}
		}
		if zeros >= bits {
			return solution
		}
	}
}

func TestPoWChallengeExpiryReplayAndRestart(t *testing.T) {
	s, url := migratedStore(t)
	ctx := t.Context()
	cfg, err := s.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PoWMode = "registration_only"
	cfg.PoWDifficultyBits = 4
	_ = usage.Config{}
	if _, err := s.UpdateConfig(ctx, usageUser(t, s, "pow-admin@example.com").ID, cfg); err != nil {
		t.Fatal(err)
	}
	service, err := pow.New(s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	challenge, err := service.Challenge(ctx, pow.PurposeRegistration, "", now)
	if err != nil {
		t.Fatal(err)
	}
	proof := pow.Proof{Nonce: challenge.Nonce, Solution: solveProof(challenge.Nonce, challenge.Difficulty)}
	if err := service.Verify(ctx, proof, pow.PurposeRegistration, "", now); err != nil {
		t.Fatal(err)
	}
	if err := service.Verify(ctx, proof, pow.PurposeRegistration, "", now); !errors.Is(err, fault.PoWInvalid) {
		t.Fatalf("replay: %v", err)
	}
	s.Close()
	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	persisted, err := pow.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	challenge2, err := persisted.Challenge(ctx, pow.PurposeRegistration, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := persisted.Verify(ctx, pow.Proof{Nonce: challenge2.Nonce, Solution: solveProof(challenge2.Nonce, challenge2.Difficulty)}, pow.PurposeRegistration, "", challenge2.ExpiresAt); !errors.Is(err, fault.PoWInvalid) {
		t.Fatalf("expired: %v", err)
	}
}

func TestPoWConcurrentConsumption(t *testing.T) {
	s, _ := migratedStore(t)
	ctx := t.Context()
	cfg, err := s.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PoWDifficultyBits = 4
	if _, err := s.UpdateConfig(ctx, usageUser(t, s, "pow-concurrent@example.com").ID, cfg); err != nil {
		t.Fatal(err)
	}
	service, err := pow.New(s)
	if err != nil {
		t.Fatal(err)
	}
	challenge, err := service.Challenge(ctx, pow.PurposeRegistration, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	proof := pow.Proof{Nonce: challenge.Nonce, Solution: solveProof(challenge.Nonce, challenge.Difficulty)}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- service.Verify(ctx, proof, pow.PurposeRegistration, "", time.Now())
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, fault.PoWInvalid) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("successes=%d", successes)
	}
}

func TestPoWIssuanceLimitPersists(t *testing.T) {
	s, url := migratedStore(t)
	ctx := t.Context()
	cfg, err := s.Config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PoWDifficultyBits = 1
	admin := usageUser(t, s, "pow-limit-admin@example.com")
	if _, err := s.UpdateConfig(ctx, admin.ID, cfg); err != nil {
		t.Fatal(err)
	}
	service, err := pow.New(s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < 30; i++ {
		if _, err := service.Challenge(ctx, pow.PurposeRegistration, "", now); err != nil {
			t.Fatalf("challenge %d: %v", i, err)
		}
	}
	if _, err := service.Challenge(ctx, pow.PurposeRegistration, "", now); !errors.Is(err, fault.RateLimited) {
		t.Fatalf("limit: %v", err)
	}
	s.Close()
	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	persisted, err := pow.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := persisted.Challenge(ctx, pow.PurposeRegistration, "", now); !errors.Is(err, fault.RateLimited) {
		t.Fatalf("persisted limit: %v", err)
	}
}

func TestAdmissionWindowPersistsAndResets(t *testing.T) {
	s, url := migratedStore(t)
	ctx := t.Context()
	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		if err := s.Take(ctx, "auth", "203.0.113.10", now, 10); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if err := s.Take(ctx, "auth", "203.0.113.10", now, 10); !errors.Is(err, fault.RateLimited) {
		t.Fatalf("limit: %v", err)
	}
	s.Close()
	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	if err := reopened.Take(ctx, "auth", "203.0.113.10", now, 10); !errors.Is(err, fault.RateLimited) {
		t.Fatalf("persisted window: %v", err)
	}
	if err := reopened.Take(ctx, "auth", "203.0.113.10", now.Add(time.Minute), 10); err != nil {
		t.Fatalf("reset: %v", err)
	}
}

func TestAdmissionWindowConcurrentLimit(t *testing.T) {
	s, _ := migratedStore(t)
	ctx := t.Context()
	now := time.Now()
	var wg sync.WaitGroup
	results := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- s.Take(ctx, "auth", "203.0.113.20", now, 10) }()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, fault.RateLimited) {
			t.Fatal(err)
		}
	}
	if successes != 10 {
		t.Fatalf("successes=%d", successes)
	}
}
