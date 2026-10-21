package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type testUsers struct{ called bool }

func (u *testUsers) Register(_ context.Context, email, password string) (user.User, error) {
	u.called = true
	if email != "a@example.com" || password != "secret" {
		return user.User{}, fault.Invalid
	}
	return user.User{ID: "owner", Email: email}, nil
}
func (*testUsers) RegisterWithCode(_ context.Context, email, password, code string) (user.User, error) {
	if code != "valid-code" {
		return user.User{}, fault.Invalid
	}
	return user.User{ID: "owner", Email: email}, nil
}
func (*testUsers) Login(context.Context, string, string) (user.Session, error) {
	return user.Session{}, fault.Unauthenticated
}
func (*testUsers) Authenticate(_ context.Context, token string) (user.User, error) {
	if token != "valid" {
		return user.User{}, fault.Unauthenticated
	}
	return user.User{ID: "owner"}, nil
}
func (*testUsers) Logout(context.Context, string) error { return nil }

func TestAccountProtocol(t *testing.T) {
	for _, tc := range []struct {
		method, path, body, content, auth string
		status                            int
	}{
		{"POST", "/users", `{"email":"a@example.com","password":"secret","registration_code":"valid-code"}`, "application/json", "", 201},
		{"POST", "/users", `{"email":"a@example.com","password":"secret","registration_code":"valid-code","admin":true}`, "application/json", "", 400},
		{"POST", "/users", `{} {}`, "application/json", "", 400},
		{"POST", "/users", `{}`, "application/json-invalid", "", 415},
		{"POST", "/users", strings.Repeat(" ", 1<<20) + `{}`, "application/json", "", 413},
		{"POST", "/sessions", `{"email":"x","password":"x"}`, "application/json", "", 401},
		{"GET", "/users/me", "", "", "", 401},
		{"GET", "/users/me", "", "", "Bearer valid", 200},
		{"GET", "/users/me", "", "", "bearer valid", 200},
		{"GET", "/users/me", "", "", "Bearer valid extra", 401},
		{"DELETE", "/sessions/current", "", "", "Bearer valid", 204},
		{"PUT", "/users/me", "", "", "Bearer valid", 405},
	} {
		t.Run(tc.method+tc.path+tc.body[:min(20, len(tc.body))], func(t *testing.T) {
			u := &testUsers{}
			h := New(Dependencies{Users: u, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", tc.content)
			r.Header.Set("Authorization", tc.auth)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if tc.status == 400 || tc.status == 413 || tc.status == 415 {
				if u.called {
					t.Fatal("invalid input reached business logic")
				}
			}
			if tc.status == 401 && w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("missing challenge")
			}
			if tc.status == 405 && w.Header().Get("Allow") != "GET" {
				t.Fatal("missing Allow")
			}
		})
	}
}

func TestAuthRateLimit(t *testing.T) {
	h := New(Dependencies{Users: &testUsers{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	for i := 0; i < 11; i++ {
		r := httptest.NewRequest("POST", "/sessions", strings.NewReader(`{"email":"x","password":"x"}`))
		r.Header.Set("Content-Type", "application/json")
		if i < 10 {
			r.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if i == 10 && (w.Code != 429 || w.Header().Get("Retry-After") == "") {
			t.Fatalf("limit: %d", w.Code)
		}
	}
}
