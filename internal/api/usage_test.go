package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type testUsage struct{ cfg usage.Config }

func (u *testUsage) Reserve(context.Context, string, time.Time) (usage.Reservation, error) {
	return usage.Reservation{}, nil
}
func (*testUsage) Release(context.Context, string) error          { return nil }
func (u *testUsage) Config(context.Context) (usage.Config, error) { return u.cfg, nil }
func (u *testUsage) UpdateConfig(_ context.Context, _ string, cfg usage.Config) (usage.Config, error) {
	u.cfg = cfg
	return cfg, nil
}

func usageService(t *testing.T, cfg usage.Config) *usage.Service {
	t.Helper()
	repo := &testUsage{cfg: cfg}
	s, err := usage.New(repo)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAdminAIConfigRequiresAdministrator(t *testing.T) {
	h := New(Dependencies{Users: &roleUsers{role: user.RoleMember}, Usage: usageService(t, usage.Config{}), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := httptest.NewRequest(http.MethodGet, "/admin/ai-config", nil)
	r.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("response = %d %s", w.Code, w.Body)
	}
}

func TestAdminAIConfigReadAndUpdate(t *testing.T) {
	repo := &testUsage{cfg: usage.Config{AIEnabled: true, AccountDaily: 5, GlobalDaily: 50, ModelCalls: 4, SearchCalls: 3}}
	service := usageService(t, repo.cfg)
	h := New(Dependencies{Users: &roleUsers{role: user.RoleAdmin}, Usage: service, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	request := func(method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/admin/ai-config", strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		r.Header.Set("Authorization", "Bearer valid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := request(http.MethodGet, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"account_daily":5`) {
		t.Fatalf("get = %d %s", w.Code, w.Body)
	}
	body := `{"ai_enabled":false,"account_daily":2,"global_daily":10,"model_calls":2,"search_calls":1,"pow_mode":"registration_only","pow_difficulty_bits":18}`
	if w := request(http.MethodPut, body); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ai_enabled":false`) {
		t.Fatalf("put = %d %s", w.Code, w.Body)
	}
	cfg, _ := service.Config(context.Background())
	if cfg.AccountDaily != 2 || cfg.AIEnabled {
		t.Fatalf("config = %+v", cfg)
	}
	if w := request(http.MethodPut, `{"ai_enabled":true,"account_daily":2,"global_daily":10,"model_calls":5,"search_calls":1,"pow_mode":"registration_only","pow_difficulty_bits":18}`); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("over max = %d %s", w.Code, w.Body)
	}
}

type quotaPlanning struct{ testPlanning }

func (quotaPlanning) Discuss(context.Context, string, string, int64, string, *pow.Proof) (planning.State, error) {
	return planning.State{}, fault.QuotaExceeded
}

func TestDiscussionQuotaAndDisabledErrors(t *testing.T) {
	for _, test := range []struct {
		err  error
		code string
	}{
		{fault.QuotaExceeded, "quota_exceeded"},
		{fault.Disabled, "ai_disabled"},
	} {
		h := New(Dependencies{Users: &testUsers{}, Trips: testTrips{}, Planning: failedPlanning{err: test.err}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		r := httptest.NewRequest(http.MethodPost, "/trips/trip/messages", strings.NewReader(`{"revision":1,"message":"x"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer valid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusTooManyRequests && test.err == fault.QuotaExceeded || w.Code != http.StatusServiceUnavailable && test.err == fault.Disabled || !strings.Contains(w.Body.String(), test.code) {
			t.Fatalf("response = %d %s", w.Code, w.Body)
		}
	}
}
