package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type readinessFunc func(context.Context) error

func (f readinessFunc) CheckReady(ctx context.Context) error { return f(ctx) }

func TestHealthDoesNotCheckDependencies(t *testing.T) {
	handler := New(Dependencies{Ready: readinessFunc(func(context.Context) error {
		t.Fatal("health must not check the database")
		return nil
	}), ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	assertResponse(t, response, http.StatusOK, `{"status":"ok"}`)
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestReadiness(t *testing.T) {
	for _, test := range []struct {
		name   string
		check  readinessFunc
		status int
		body   string
	}{
		{"ready", func(context.Context) error { return nil }, 200, `{"status":"ready"}`},
		{"unavailable", func(context.Context) error { return errors.New("private database details") }, 503, `{"status":"not_ready"}`},
		{"timeout", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, 503, `{"status":"not_ready"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := New(Dependencies{Ready: test.check, ReadyTimeout: 20 * time.Millisecond, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ready", nil))
			assertResponse(t, response, test.status, test.body)
			if got := response.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
		})
	}
}

func TestReadinessPropagatesRequestCancellation(t *testing.T) {
	called := false
	handler := New(Dependencies{Ready: readinessFunc(func(ctx context.Context) error {
		called = true
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("context error = %v", ctx.Err())
		}
		return ctx.Err()
	}), ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ready", nil).WithContext(ctx))
	assertResponse(t, response, 503, `{"status":"not_ready"}`)
	if !called {
		t.Fatal("readiness checker was not called")
	}
}

func TestRouting(t *testing.T) {
	handler := New(Dependencies{Ready: readinessFunc(func(context.Context) error { return nil }), ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	for _, test := range []struct {
		method string
		path   string
		status int
		body   string
	}{
		{http.MethodPost, "/health", 405, `{"error":"method_not_allowed"}`},
		{http.MethodPost, "/ready", 405, `{"error":"method_not_allowed"}`},
		{http.MethodGet, "/missing", 404, `{"error":"not_found"}`},
		{http.MethodGet, "/health/", 404, `{"error":"not_found"}`},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
			assertResponse(t, response, test.status, test.body)
			if test.status == 405 && response.Header().Get("Allow") != http.MethodGet {
				t.Fatal("method rejection must advertise GET")
			}
		})
	}
}

func TestRecoveryDoesNotExposePanic(t *testing.T) {
	handler := New(Dependencies{Ready: readinessFunc(func(context.Context) error { panic("private details") }), ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ready", nil))
	assertResponse(t, response, 500, `{"error":"internal_server_error"}`)
}

func assertResponse(t *testing.T, response *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if response.Code != status || response.Body.String() != body {
		t.Fatalf("response = %d %s; want %d %s", response.Code, response.Body.String(), status, body)
	}
	if !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("Content-Type = %q", response.Header().Get("Content-Type"))
	}
}
