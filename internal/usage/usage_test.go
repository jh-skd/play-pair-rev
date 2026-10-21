package usage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type memoryLimiter struct {
	config Config
	used   int
}

func (l *memoryLimiter) Reserve(_ context.Context, _ string, now time.Time) (Reservation, error) {
	if !l.config.AIEnabled {
		return Reservation{}, fault.Disabled
	}
	if l.config.AccountDaily == 0 || l.used >= l.config.AccountDaily || l.used >= l.config.GlobalDaily {
		return Reservation{}, fault.QuotaExceeded
	}
	l.used++
	return Reservation{ID: "reservation", Date: now.UTC().Format("2006-01-02")}, nil
}
func (l *memoryLimiter) Release(context.Context, string) error  { l.used--; return nil }
func (l *memoryLimiter) Config(context.Context) (Config, error) { return l.config, nil }

func TestReserveHonorsSwitchAndQuotas(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	l := &memoryLimiter{config: Config{AIEnabled: false, AccountDaily: 5, GlobalDaily: 50}}
	s, err := New(l)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reserve(ctx, "user", now); !errors.Is(err, fault.Disabled) {
		t.Fatalf("disabled: %v", err)
	}
	l.config.AIEnabled = true
	l.config.AccountDaily = 0
	if _, err := s.Reserve(ctx, "user", now); !errors.Is(err, fault.QuotaExceeded) {
		t.Fatalf("zero quota: %v", err)
	}
	l.config.AccountDaily = 5
	for i := 0; i < 5; i++ {
		if _, err := s.Reserve(ctx, "user", now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Reserve(ctx, "user", now); !errors.Is(err, fault.QuotaExceeded) {
		t.Fatalf("account limit: %v", err)
	}
}

func (l *memoryLimiter) UpdateConfig(_ context.Context, _ string, cfg Config) (Config, error) {
	l.config = cfg
	return cfg, nil
}
