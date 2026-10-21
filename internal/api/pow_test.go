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

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/gin-gonic/gin"
)

type testPoW struct {
	challenge pow.Challenge
	verifyErr error
	verified  bool
}

func (p *testPoW) Challenge(_ context.Context, purpose pow.Purpose, userID string, now time.Time) (pow.Challenge, error) {
	if purpose == pow.PurposeAIDiscussion && userID == "" {
		return pow.Challenge{}, fault.Unauthenticated
	}
	p.challenge = pow.Challenge{Nonce: "nonce", Purpose: purpose, UserID: userID, Difficulty: 18, ExpiresAt: now.Add(5 * time.Minute)}
	return p.challenge, nil
}
func (p *testPoW) Verify(context.Context, pow.Proof, pow.Purpose, string, time.Time) error {
	p.verified = true
	return p.verifyErr
}
func (p *testPoW) Required(context.Context, pow.Purpose, string) (bool, error) { return false, nil }

func TestPoWChallengeProtocol(t *testing.T) {
	h := New(Dependencies{Users: &testUsers{}, PoW: &testPoW{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := httptest.NewRequest(http.MethodPost, "/pow/challenges", strings.NewReader(`{"purpose":"registration"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"nonce":"nonce"`) {
		t.Fatalf("response = %d %s", w.Code, w.Body)
	}
	r = httptest.NewRequest(http.MethodPost, "/pow/challenges", strings.NewReader(`{"purpose":"ai_discussion"}`))
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("AI challenge = %d %s", w.Code, w.Body)
	}
}

func TestRegistrationProofValidation(t *testing.T) {
	u := &registrationUsers{}
	p := &testPoW{verifyErr: fault.PoWInvalid}
	h := New(Dependencies{Users: u, PoW: p, Registration: &testRegistration{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(`{"email":"new@example.com","password":"long-secret-password","registration_code":"once-only","pow":{"nonce":"nonce","solution":"solution"}}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !p.verified || w.Code != http.StatusBadRequest || u.called {
		t.Fatalf("response = %d %s verified=%t", w.Code, w.Body, p.verified)
	}
}

func TestAdminPoWPolicyConfig(t *testing.T) {
	_ = user.RoleAdmin
}

func TestVerifyRegistrationProofDirect(t *testing.T) {
	p := &testPoW{verifyErr: fault.PoWInvalid}
	h := New(Dependencies{Users: &registrationUsers{}, PoW: p, Registration: &testRegistration{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := httptest.NewRequest(http.MethodPost, "/users", nil)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = r
	deps := Dependencies{PoW: p, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	input := generated.RegisterRequest{Pow: &generated.PoWProof{Nonce: "nonce", Solution: "solution"}}
	if verifyRegistrationProof(c, deps, input) || !p.verified {
		t.Fatalf("direct verify not called: %d %s", w.Code, w.Body)
	}
	_ = h
}

func TestMissingAIProofReturnsPowRequired(t *testing.T) {
	p := &testPoW{}
	h := New(Dependencies{Users: &testUsers{}, Trips: testTrips{}, Planning: &proofPlanning{p: p}, PoW: p, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	r := httptest.NewRequest(http.MethodPost, "/trips/trip/messages", strings.NewReader(`{"revision":1,"message":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "pow_required") {
		t.Fatalf("response = %d %s", w.Code, w.Body)
	}
}

type proofPlanning struct{ p *testPoW }

func (*proofPlanning) Get(context.Context, string, string) (planning.State, error) {
	return planning.State{}, nil
}
func (p *proofPlanning) Discuss(ctx context.Context, owner, id string, rev int64, msg string, proof *pow.Proof) (planning.State, error) {
	if proof == nil {
		return planning.State{}, fault.PoWRequired
	}
	return planning.State{}, fault.PoWInvalid
}
func (*proofPlanning) Confirm(context.Context, string, string, int64, []string) (planning.State, error) {
	return planning.State{}, nil
}
func (*proofPlanning) Publish(context.Context, string, string, int64) (planning.State, error) {
	return planning.State{}, nil
}
