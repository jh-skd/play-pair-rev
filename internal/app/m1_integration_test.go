//go:build integration

package app

import (
	"context"
	"crypto/sha256"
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
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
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
	proofs, err := pow.New(store)
	if err != nil {
		t.Fatal(err)
	}
	handler := api.New(api.Dependencies{Ready: store, ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Users: users, Trips: trip.New(store), Planning: service, Admins: admins, Registration: registrations, PoW: proofs})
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
	registrationProof := powProof(t, proofs, pow.PurposeRegistration, "", time.Now())
	credentials := fmt.Sprintf(`{"email":"owner@example.com","password":"long-test-password","registration_code":%q,"pow":{"nonce":%q,"solution":%q}}`, firstCode.Plaintext, registrationProof.Nonce, registrationProof.Solution)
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
	otherProof := powProof(t, proofs, pow.PurposeRegistration, "", time.Now())
	other := fmt.Sprintf(`{"email":"other@example.com","password":"long-test-password","registration_code":%q,"pow":{"nonce":%q,"solution":%q}}`, secondCode.Plaintext, otherProof.Nonce, otherProof.Solution)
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

func TestAIQuotaAndSwitchIntegration(t *testing.T) {
	store := m1Store(t)
	ctx := t.Context()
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
	quotas, err := usage.New(store)
	if err != nil {
		t.Fatal(err)
	}
	operator, err := users.Register(ctx, "operator2@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admins.Promote(ctx, operator.Email, "integration-test"); err != nil {
		t.Fatal(err)
	}
	code, err := registrations.Create(ctx, operator.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	u, err := users.RegisterWithCode(ctx, "quota-user@example.com", "long-test-password", code.Plaintext)
	if err != nil {
		t.Fatal(err)
	}
	planner := planning.New(store, &m1Generator{draft: nil}, time.Second)
	planner.SetQuota(quotas)
	proofs, err := pow.New(store)
	if err != nil {
		t.Fatal(err)
	}
	handler := api.New(api.Dependencies{Ready: store, ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Users: users, Trips: trip.New(store), Planning: planner, Admins: admins, Registration: registrations, Usage: quotas, PoW: proofs})
	request := func(method, path, token, body string, status int, target any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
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
	request("POST", "/sessions", "", `{"email":"operator2@example.com","password":"long-test-password"}`, 201, &operatorSession)
	cfg := `{"ai_enabled":false,"account_daily":5,"global_daily":50,"model_calls":4,"search_calls":3,"pow_mode":"registration_only","pow_difficulty_bits":18}`
	request("PUT", "/admin/ai-config", operatorSession.Token, cfg, 200, nil)
	var userSession user.Session
	request("POST", "/sessions", "", `{"email":"quota-user@example.com","password":"long-test-password"}`, 201, &userSession)
	var p trip.Trip
	request("POST", "/trips", userSession.Token, `{"idea":"disabled AI"}`, 201, &p)
	request("POST", "/trips/"+p.ID+"/messages", userSession.Token, `{"revision":1,"message":"hello"}`, 503, nil)
	var state planning.State
	request("GET", "/trips/"+p.ID+"/planning", userSession.Token, "", 200, &state)
	if state.Revision != 1 || len(state.Messages) != 0 {
		t.Fatalf("disabled AI saved input: %+v", state)
	}
	request("PUT", "/trips/"+p.ID+"/idea", userSession.Token, `{"revision":1,"idea":"non-AI edit"}`, 200, nil)
	cfg = `{"ai_enabled":true,"account_daily":0,"global_daily":50,"model_calls":4,"search_calls":3,"pow_mode":"registration_only","pow_difficulty_bits":18}`
	request("PUT", "/admin/ai-config", operatorSession.Token, cfg, 200, nil)
	request("POST", "/trips/"+p.ID+"/messages", userSession.Token, `{"revision":2,"message":"quota"}`, 429, nil)
	request("GET", "/trips/"+p.ID+"/planning", userSession.Token, "", 200, &state)
	if state.Revision != 2 || len(state.Messages) != 0 {
		t.Fatalf("quota failure saved input: %+v", state)
	}
	if u.Role != user.RoleMember {
		t.Fatal(u)
	}
}

func powProof(t *testing.T, service *pow.Service, purpose pow.Purpose, userID string, now time.Time) pow.Proof {
	t.Helper()
	challenge, err := service.Challenge(t.Context(), purpose, userID, now)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		solution := fmt.Sprintf("%08x", i)
		sum := sha256.Sum256([]byte(challenge.Nonce + solution))
		zeros := 0
		done := false
		for _, b := range sum[:] {
			for bit := 7; bit >= 0; bit-- {
				if b&(1<<bit) == 0 {
					zeros++
				} else {
					done = true
					break
				}
			}
			if done {
				break
			}
		}
		if zeros >= challenge.Difficulty {
			return pow.Proof{Nonce: challenge.Nonce, Solution: solution}
		}
	}
}

func TestAIPoWPolicyIntegration(t *testing.T) {
	store := m1Store(t)
	ctx := t.Context()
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
	quotas, err := usage.New(store)
	if err != nil {
		t.Fatal(err)
	}
	proofs, err := pow.New(store)
	if err != nil {
		t.Fatal(err)
	}
	operator, err := users.Register(ctx, "pow-operator@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admins.Promote(ctx, operator.Email, "integration-test"); err != nil {
		t.Fatal(err)
	}
	code, err := registrations.Create(ctx, operator.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	registrationProof := powProof(t, proofs, pow.PurposeRegistration, "", time.Now())
	u, err := users.RegisterWithCode(ctx, "pow-user@example.com", "long-test-password", code.Plaintext)
	if err != nil {
		t.Fatal(err)
	}
	_ = registrationProof
	planner := planning.New(store, &m1Generator{draft: nil}, time.Second)
	planner.SetQuota(quotas)
	planner.SetPoW(proofs)
	handler := api.New(api.Dependencies{Ready: store, ReadyTimeout: time.Second, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Users: users, Trips: trip.New(store), Planning: planner, Admins: admins, Registration: registrations, Usage: quotas, PoW: proofs})
	request := func(method, path, token, body string, status int, target any) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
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
	var adminSession, userSession user.Session
	request("POST", "/sessions", "", `{"email":"pow-operator@example.com","password":"long-test-password"}`, 201, &adminSession)
	request("POST", "/sessions", "", `{"email":"pow-user@example.com","password":"long-test-password"}`, 201, &userSession)
	cfg := `{"ai_enabled":true,"account_daily":5,"global_daily":50,"model_calls":4,"search_calls":3,"pow_mode":"all_ai","pow_difficulty_bits":4}`
	request("PUT", "/admin/ai-config", adminSession.Token, cfg, 200, nil)
	var tripValue trip.Trip
	request("POST", "/trips", userSession.Token, `{"idea":"pow"}`, 201, &tripValue)
	request("POST", "/trips/"+tripValue.ID+"/messages", userSession.Token, `{"revision":1,"message":"missing proof"}`, 403, nil)
	if u.ID == "" {
		t.Fatal("missing user")
	}
}
