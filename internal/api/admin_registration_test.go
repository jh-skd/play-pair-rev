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
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type testRegistration struct {
	created registration.Created
	codes   []registration.Code
}

func (r *testRegistration) Create(_ context.Context, actor string, _ time.Time) (registration.Created, error) {
	now := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	code := registration.Code{ID: "code", State: registration.StateAvailable, CreatedBy: actor, CreatedAt: now, ExpiresAt: now}
	code.Plaintext = "once-only"
	r.created = registration.Created{Code: code}
	return r.created, nil
}
func (r *testRegistration) List(context.Context) ([]registration.Code, error) { return r.codes, nil }
func (r *testRegistration) Revoke(_ context.Context, id string, _ time.Time) error {
	if id != "code" {
		return fault.NotFound
	}
	return nil
}

type registrationUsers struct{ called bool }

func (*registrationUsers) Register(context.Context, string, string) (user.User, error) {
	return user.User{}, fault.Invalid
}
func (*registrationUsers) Login(context.Context, string, string) (user.Session, error) {
	return user.Session{}, fault.Unauthenticated
}
func (*registrationUsers) Authenticate(context.Context, string) (user.User, error) {
	return user.User{}, fault.Unauthenticated
}
func (*registrationUsers) Logout(context.Context, string) error { return nil }

func (u *registrationUsers) RegisterWithCode(_ context.Context, email, password, code string) (user.User, error) {
	u.called = true
	if code != "once-only" {
		return user.User{}, fault.Invalid
	}
	return user.User{ID: "new", Email: email, Role: user.RoleMember}, nil
}

func TestRegistrationRequiresCode(t *testing.T) {
	u := &registrationUsers{}
	h := New(Dependencies{Users: u, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(`{"email":"new@example.com","password":"long-secret-password"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnprocessableEntity || u.called {
		t.Fatalf("response = %d %s called=%t", w.Code, w.Body, u.called)
	}
}

func TestRegistrationCodeAdminSurface(t *testing.T) {
	r := &testRegistration{codes: []registration.Code{{ID: "code", State: registration.StateAvailable}}}
	h := New(Dependencies{
		Users: &roleUsers{role: user.RoleAdmin}, Admins: &testAdmins{}, Registration: r,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	create := httptest.NewRequest(http.MethodPost, "/admin/registration-codes", nil)
	create.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, create)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"plaintext":"once-only"`) {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	list := httptest.NewRequest(http.MethodGet, "/admin/registration-codes", nil)
	list.Header.Set("Authorization", "Bearer valid")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, list)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "once-only") {
		t.Fatalf("list = %d %s", w.Code, w.Body)
	}
	revoke := httptest.NewRequest(http.MethodDelete, "/admin/registration-codes/code", nil)
	revoke.Header.Set("Authorization", "Bearer valid")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, revoke)
	if w.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d %s", w.Code, w.Body)
	}
}

func TestRegistrationCodeAdminRejectsMember(t *testing.T) {
	h := New(Dependencies{
		Users: &roleUsers{role: user.RoleMember}, Admins: &testAdmins{}, Registration: &testRegistration{},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	r := httptest.NewRequest(http.MethodGet, "/admin/registration-codes", nil)
	r.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("response = %d %s", w.Code, w.Body)
	}
}
