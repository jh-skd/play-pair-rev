// Package weather resolves short destination forecasts with a bounded cache.
package weather

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type Day struct {
	Date             string  `json:"date"`
	TextDay          string  `json:"text_day"`
	TextNight        string  `json:"text_night"`
	TempMax          int     `json:"temp_max"`
	TempMin          int     `json:"temp_min"`
	Icon             string  `json:"icon"`
	Precip           float64 `json:"precip_mm"`
	Probability      int     `json:"precipitation_probability"`
	ProbabilityKnown bool    `json:"probability_known"`
}

type Forecast struct {
	Location  string `json:"location"`
	Reference bool   `json:"reference"`
	Days      []Day  `json:"days"`
}

type Provider interface {
	Forecast(context.Context, string, int) (Forecast, error)
	History(context.Context, string, string, string) (Forecast, error)
}

type entry struct {
	value   Forecast
	expires time.Time
}

type Service struct {
	provider Provider
	mu       sync.Mutex
	cache    map[string]entry
	now      func() time.Time
	ttl      time.Duration
	max      int
}

func New(provider Provider) (*Service, error) {
	if provider == nil {
		return nil, fault.Invalid
	}
	return &Service{provider: provider, cache: make(map[string]entry), now: time.Now, ttl: 30 * time.Minute, max: 128}, nil
}

func (s *Service) Forecast(ctx context.Context, query string, days int) (Forecast, error) {
	query = strings.TrimSpace(query)
	if query == "" || len([]rune(query)) > 80 || days < 1 || days > 10 {
		return Forecast{}, fault.Invalid
	}
	key := strings.ToLower(query) + "\x00" + string(rune('0'+days))
	s.mu.Lock()
	if cached, ok := s.cache[key]; ok && s.now().Before(cached.expires) {
		s.mu.Unlock()
		return cached.value, nil
	}
	s.mu.Unlock()
	value, err := s.provider.Forecast(ctx, query, days)
	if err != nil {
		return Forecast{}, err
	}
	if len(value.Days) > days {
		value.Days = value.Days[:days]
	}
	s.mu.Lock()
	if len(s.cache) >= s.max {
		for cacheKey := range s.cache {
			delete(s.cache, cacheKey)
			break
		}
	}
	s.cache[key] = entry{value: value, expires: s.now().Add(s.ttl)}
	s.mu.Unlock()
	return value, nil
}

func (s *Service) History(ctx context.Context, query, start, end string) (Forecast, error) {
	query = strings.TrimSpace(query)
	if query == "" || len([]rune(query)) > 80 || !validDate(start) || !validDate(end) || start > end {
		return Forecast{}, fault.Invalid
	}
	key := "history\x00" + strings.ToLower(query) + "\x00" + start + "\x00" + end
	s.mu.Lock()
	if cached, ok := s.cache[key]; ok && s.now().Before(cached.expires) {
		s.mu.Unlock()
		return cached.value, nil
	}
	s.mu.Unlock()
	value, err := s.provider.History(ctx, query, start, end)
	if err != nil {
		return Forecast{}, err
	}
	s.mu.Lock()
	s.cache[key] = entry{value: value, expires: s.now().Add(s.ttl)}
	s.mu.Unlock()
	return value, nil
}

func validDate(value string) bool {
	_, err := time.Parse(time.DateOnly, value)
	return err == nil
}
