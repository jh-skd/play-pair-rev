package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type testAdmins struct{ events []admin.Event }

func (*testAdmins) Promote(context.Context, string, string) (user.User, error) {
	return user.User{}, nil
}
func (a *testAdmins) Events(context.Context) ([]admin.Event, error) { return a.events, nil }

func TestAdminAuditRequiresAdministrator(t *testing.T) {
	h := New(Dependencies{
		Users:  &roleUsers{role: user.RoleMember},
		Admins: &testAdmins{},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	r := httptest.NewRequest(http.MethodGet, "/admin/audit", nil)
	r.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || w.Body.String() != `{"error":"forbidden"}` {
		t.Fatalf("response = %d %s", w.Code, w.Body)
	}
}

func TestAdminAuditAllowsAdministrator(t *testing.T) {
	h := New(Dependencies{
		Users: &roleUsers{role: user.RoleAdmin},
		Admins: &testAdmins{events: []admin.Event{{
			ID: "audit", ActorID: "actor", Action: "promote_admin", Target: "target@example.com",
		}}},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	r := httptest.NewRequest(http.MethodGet, "/admin/audit", nil)
	r.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d %s", w.Code, w.Body)
	}
	var response struct {
		Events []struct {
			ID      string            `json:"id"`
			ActorID string            `json:"actor_id"`
			Action  string            `json:"action"`
			Target  string            `json:"target"`
			Before  map[string]string `json:"before"`
			After   map[string]string `json:"after"`
		} `json:"events"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.Events) != 1 || response.Events[0].ID != "audit" || response.Events[0].Before == nil {
		t.Fatalf("response = %d %s (%v)", w.Code, w.Body, err)
	}
}

type roleUsers struct{ role user.Role }

func (*roleUsers) Register(context.Context, string, string) (user.User, error) {
	return user.User{}, nil
}
func (*roleUsers) RegisterWithCode(context.Context, string, string, string) (user.User, error) {
	return user.User{}, nil
}
func (*roleUsers) Login(context.Context, string, string) (user.Session, error) {
	return user.Session{}, nil
}
func (u *roleUsers) Authenticate(context.Context, string) (user.User, error) {
	return user.User{ID: "owner", Role: u.role}, nil
}
func (*roleUsers) Logout(context.Context, string) error { return nil }
