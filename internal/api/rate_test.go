package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type testRateWindows struct {
	mu     sync.Mutex
	counts map[string]int
	limit  int
}

func (r *testRateWindows) Take(_ context.Context, scope, subject string, _ time.Time, limit int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := scope + ":" + subject
	r.counts[key]++
	if r.counts[key] > limit {
		return fault.RateLimited
	}
	return nil
}

func TestUntrustedForwardedHeaderCannotBypassAuthLimit(t *testing.T) {
	r := &testRateWindows{counts: map[string]int{}}
	h := New(Dependencies{Users: &testUsers{}, RateWindows: r, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	for i := 0; i < 11; i++ {
		req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(`{"email":"x","password":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if i == 10 && w.Code != http.StatusTooManyRequests {
			t.Fatalf("untrusted header bypassed limit: %d %s", w.Code, w.Body)
		}
	}
}

func TestTrustedProxyUsesForwardedClientIP(t *testing.T) {
	r := &testRateWindows{counts: map[string]int{}}
	h := New(Dependencies{Users: &testUsers{}, RateWindows: r, TrustedProxies: []string{"127.0.0.1/32"}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	for _, ip := range []string{"203.0.113.1", "203.0.113.2"} {
		req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(`{"email":"x","password":"x"}`))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", ip)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("trusted proxy IP %s unexpectedly limited", ip)
		}
	}
	if len(r.counts) != 2 {
		t.Fatalf("counts = %#v", r.counts)
	}
}
