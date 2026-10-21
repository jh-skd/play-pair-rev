//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/api"
	"github.com/Jason-skd/play-pair-rev/internal/db"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/jackc/pgx/v5"
)

func m1Store(t *testing.T) *db.Store {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("m1_%d", time.Now().UnixNano())
	name := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		_ = conn.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(cleanup, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
		_ = conn.Close(cleanup)
	})
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	if err := db.Migrate(ctx, u.String(), "up", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

type m1Generator struct {
	draft *plan.Draft
	fail  bool
}

func (g *m1Generator) Generate(context.Context, planning.Input) (planning.Output, error) {
	if g.fail {
		return planning.Output{}, fault.Unavailable
	}
	return planning.Output{Reply: "请核对并确认预算假设", Draft: g.draft}, nil
}
func TestM1APIIntegration(t *testing.T) {
	store := m1Store(t)
	users, err := user.New(store)
	if err != nil {
		t.Fatal(err)
	}
	admins, err := admin.New(store)
	if err != nil {
		t.Fatal(err)
	}
	registrations, err := registration.New(store)
	if err != nil {
		t.Fatal(err)
	}
	operator, err := users.Register(t.Context(), "operator@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admins.Promote(t.Context(), operator.Email, "integration-test"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var d plan.Draft
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	generator := &m1Generator{draft: &d}
	service := planning.New(store, generator, time.Second)
	handler := api.New(api.Dependencies{Ready: store, ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Users: users, Trips: trip.New(store), Planning: service, Admins: admins, Registration: registrations})
	request := func(method, path, token, body string, status int, target any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(t.Context())
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		if target != nil {
			if err := json.Unmarshal(w.Body.Bytes(), target); err != nil {
				t.Fatal(err)
			}
		}
	}
	var operatorSession user.Session
	request("POST", "/sessions", "", `{"email":"operator@example.com","password":"long-test-password"}`, 201, &operatorSession)
	var firstCode struct {
		Plaintext string `json:"plaintext"`
	}
	request("POST", "/admin/registration-codes", operatorSession.Token, "", 201, &firstCode)
	var secondCode struct {
		Plaintext string `json:"plaintext"`
	}
	request("POST", "/admin/registration-codes", operatorSession.Token, "", 201, &secondCode)
	credentials := fmt.Sprintf(`{"email":"owner@example.com","password":"long-test-password","registration_code":%q}`, firstCode.Plaintext)
	request("POST", "/users", "", credentials, 201, nil)
	var session user.Session
	login := `{"email":"owner@example.com","password":"long-test-password"}`
	request("POST", "/sessions", "", login, 201, &session)
	token := session.Token
	var p trip.Trip
	request("POST", "/trips", token, `{"idea":"想寒假出去玩"}`, 201, &p)
	base := "/trips/" + p.ID
	request("GET", base, "", "", 401, nil)
	var state planning.State
	request("GET", base+"/planning", token, "", 200, &state)
	if state.Revision != 1 || state.Draft != nil {
		t.Fatal(state)
	}
	request("GET", base+"/plan", token, "", 404, nil)
	request("POST", base+"/messages", token, `{"revision":1,"message":"两人去杭州，预算400元"}`, 200, &state)
	if state.Revision != 3 || state.Draft == nil || len(state.Messages) != 2 {
		t.Fatal(state)
	}
	request("POST", base+"/plan", token, `{"revision":3}`, 409, nil)
	request("PUT", base+"/assumptions", token, `{"revision":2,"assumption_ids":["budget"]}`, 409, nil)
	request("PUT", base+"/assumptions", token, `{"revision":3,"assumption_ids":["budget"]}`, 200, &state)
	var version planning.Version
	request("POST", base+"/plan", token, fmt.Sprintf(`{"revision":%d}`, state.Revision), 200, &version)
	if version.Number != 1 || version.Draft.Title != "杭州一日游" || len(version.Confirmed) != 1 {
		t.Fatal(version)
	}
	var repeat planning.Version
	request("POST", base+"/plan", token, `{"revision":1}`, 200, &repeat)
	if !repeat.PublishedAt.Equal(version.PublishedAt) {
		t.Fatal("not idempotent")
	}
	request("GET", base+"/planning", token, "", 200, &state)
	revision := state.Revision
	request("PUT", base+"/idea", token, fmt.Sprintf(`{"revision":%d,"idea":"change"}`, revision), 409, nil)
	request("POST", base+"/messages", token, fmt.Sprintf(`{"revision":%d,"message":"change"}`, revision), 409, nil)
	request("PUT", base+"/assumptions", token, fmt.Sprintf(`{"revision":%d,"assumption_ids":[]}`, revision), 409, nil)
	// Another authenticated account cannot discover the project or any planning data.
	other := fmt.Sprintf(`{"email":"other@example.com","password":"long-test-password","registration_code":%q}`, secondCode.Plaintext)
	request("POST", "/users", "", other, 201, nil)
	var otherSession user.Session
	otherLogin := `{"email":"other@example.com","password":"long-test-password"}`
	request("POST", "/sessions", "", otherLogin, 201, &otherSession)
	for _, path := range []string{base, base + "/planning", base + "/plan"} {
		request("GET", path, otherSession.Token, "", 404, nil)
	}
	request("POST", base+"/messages", otherSession.Token, `{"revision":1,"message":"read"}`, 404, nil)
	// Dependency failure keeps the message and exposes no dependency details.
	var second trip.Trip
	request("POST", "/trips", token, `{"idea":"另一个点子"}`, 201, &second)
	generator.fail = true
	var failed struct {
		Error      string `json:"error"`
		InputSaved bool   `json:"input_saved"`
		Revision   int64  `json:"revision"`
	}
	request("POST", "/trips/"+second.ID+"/messages", token, `{"revision":1,"message":"再聊聊"}`, 503, &failed)
	if failed.Error != "dependency_unavailable" || !failed.InputSaved || failed.Revision != 2 {
		t.Fatalf("failed discussion response: %+v", failed)
	}
	request("POST", "/trips/"+second.ID+"/messages", token, `{"revision":1,"message":"重复"}`, 409, nil)
	request("GET", "/trips/"+second.ID+"/planning", token, "", 200, &state)
	if len(state.Messages) != 1 || state.Revision != 2 || len(state.Problems) == 0 {
		t.Fatal("failed input lost")
	}
	request("DELETE", "/sessions/current", token, "", 204, nil)
	request("GET", "/users/me", token, "", 401, nil)
}
