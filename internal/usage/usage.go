// Package usage owns durable AI discussion quotas and runtime AI policy.
package usage

import (
	"context"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

const (
	DefaultAccountDaily = 5
	DefaultGlobalDaily  = 50
	MaxModelCalls       = 4
	MaxSearchCalls      = 3
)

type Config struct {
	AIEnabled         bool
	AccountDaily      int
	GlobalDaily       int
	ModelCalls        int
	SearchCalls       int
	PoWMode           string
	PoWDifficultyBits int
}

type Reservation struct {
	ID     string
	Date   string
	Config Config
}

type Repository interface {
	Reserve(context.Context, string, time.Time) (Reservation, error)
	Release(context.Context, string) error
	Config(context.Context) (Config, error)
	UpdateConfig(context.Context, string, Config) (Config, error)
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

func (s *Service) Reserve(ctx context.Context, owner string, now time.Time) (Reservation, error) {
	if owner == "" {
		return Reservation{}, fault.Invalid
	}
	return s.repo.Reserve(ctx, owner, now)
}

func (s *Service) Release(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	return s.repo.Release(ctx, id)
}

func (s *Service) Config(ctx context.Context) (Config, error) {
	return s.repo.Config(ctx)
}

func (s *Service) UpdateConfig(ctx context.Context, actor string, cfg Config) (Config, error) {
	if actor == "" || cfg.AccountDaily < 0 || cfg.GlobalDaily < 0 || cfg.ModelCalls < 0 || cfg.ModelCalls > MaxModelCalls || cfg.SearchCalls < 0 || cfg.SearchCalls > MaxSearchCalls || cfg.PoWDifficultyBits < 0 || cfg.PoWDifficultyBits > 64 || (cfg.PoWMode != "off" && cfg.PoWMode != "registration_only" && cfg.PoWMode != "all_ai") {
		return Config{}, fault.Invalid
	}
	return s.repo.UpdateConfig(ctx, actor, cfg)
}

type limitsKey struct{}

func WithLimits(ctx context.Context, modelCalls, searchCalls int) context.Context {
	return context.WithValue(ctx, limitsKey{}, [2]int{modelCalls, searchCalls})
}

func Limits(ctx context.Context) (modelCalls, searchCalls int) {
	limits, ok := ctx.Value(limitsKey{}).([2]int)
	if !ok {
		return MaxModelCalls, MaxSearchCalls
	}
	return limits[0], limits[1]
}
