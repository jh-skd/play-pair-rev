package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
)

type testNegotiation struct {
	snapshot  negotiation.Snapshot
	changed   bool
	err       error
	message   negotiation.DiscussionMessage
	call      negotiation.AICall
	require   negotiation.Requirement
	position  negotiation.MemberPosition
	candidate negotiation.Candidate
	proposal  negotiation.PlanProposal

	messageInput      *negotiation.Reference
	requirementIn     negotiation.CreateRequirementInput
	positionInput     negotiation.SetPositionInput
	candidateInput    negotiation.CreateCandidateInput
	resolveInput      negotiation.ResolveCandidateInput
	proposalInput     negotiation.CreateProposalInput
	assistInstruction string
	assistBase        string
	afterCursor       int64
	appliedRevision   int64
}

func (n *testNegotiation) Snapshot(
	_ context.Context, _, _ string, after int64,
) (negotiation.Snapshot, bool, error) {
	n.afterCursor = after
	return n.snapshot, n.changed, n.err
}
func (n *testNegotiation) Messages(
	context.Context, string, string, int32, int64,
) ([]negotiation.DiscussionMessage, error) {
	return []negotiation.DiscussionMessage{n.message}, n.err
}
func (n *testNegotiation) CreateMessage(
	_ context.Context, _, _ string, _ string, reference *negotiation.Reference,
) (negotiation.DiscussionMessage, error) {
	n.messageInput = reference
	return n.message, n.err
}
func (n *testNegotiation) CreateRequirement(
	_ context.Context, _, _ string, input negotiation.CreateRequirementInput,
) (negotiation.Requirement, error) {
	n.requirementIn = input
	return n.require, n.err
}
func (n *testNegotiation) WithdrawRequirement(context.Context, string, string, string) error {
	return n.err
}
func (n *testNegotiation) SetPosition(
	_ context.Context, _, _ string, input negotiation.SetPositionInput,
) (negotiation.MemberPosition, error) {
	n.positionInput = input
	return n.position, n.err
}
func (n *testNegotiation) CreateCandidate(
	_ context.Context, _, _ string, input negotiation.CreateCandidateInput,
) (negotiation.Candidate, error) {
	n.candidateInput = input
	return n.candidate, n.err
}
func (n *testNegotiation) ResolveCandidate(
	_ context.Context, _, _, _ string, input negotiation.ResolveCandidateInput,
) (negotiation.Candidate, error) {
	n.resolveInput = input
	return n.candidate, n.err
}
func (n *testNegotiation) CreateProposal(
	_ context.Context, _, _ string, input negotiation.CreateProposalInput,
) (negotiation.PlanProposal, error) {
	n.proposalInput = input
	return n.proposal, n.err
}
func (n *testNegotiation) ConfirmProposal(
	context.Context, string, string, string,
) (negotiation.PlanProposal, error) {
	return n.proposal, n.err
}
func (n *testNegotiation) ApplyProposal(
	_ context.Context, _, _, _ string, revision int64,
) (negotiation.PlanProposal, error) {
	n.appliedRevision = revision
	applied := n.proposal
	applied.Status = negotiation.ProposalApplied
	applied.AppliedRevision = revision + 1
	return applied, n.err
}
func (n *testNegotiation) WithdrawProposal(context.Context, string, string, string) error {
	return n.err
}
func (n *testNegotiation) DiscussAI(
	_ context.Context, _, _ string, _ negotiation.AITask, _ string, _ *pow.Proof,
) (negotiation.AICall, error) {
	return n.call, n.err
}
func (n *testNegotiation) AssistPlan(
	_ context.Context, _, _, instruction, base string, _ *pow.Proof,
) (negotiation.PlanProposal, error) {
	n.assistInstruction = instruction
	n.assistBase = base
	return n.proposal, n.err
}

func negotiationFixture(t *testing.T) (*testNegotiation, plan.Draft, time.Time) {
	t.Helper()
	draft := loadPlanDraft(t)
	now := time.Date(2026, 10, 29, 8, 0, 0, 0, time.UTC)
	service := &testNegotiation{
		changed: true,
		snapshot: negotiation.Snapshot{
			TripID: "trip", Cursor: 4, CurrentRevision: 2,
			CurrentPlan: draft,
			Members:     []negotiation.Member{{ID: "owner", IsSelf: true}, {ID: "member"}},
			Messages: []negotiation.DiscussionMessage{{
				ID: "message", Sequence: 1, Role: negotiation.MemberMessage,
				AuthorID: "member", Content: "支持西湖", CreatedAt: now,
			}},
			PositionSummaries: []negotiation.TargetPositionSummary{{
				TargetType: negotiation.CandidateTarget, TargetID: "candidate",
				Supporters: []string{"member"}, Opposers: []string{},
				Undeclared: []string{"owner"},
			}},
		},
		message: negotiation.DiscussionMessage{
			ID: "message", Sequence: 1, Role: negotiation.MemberMessage,
			AuthorID: "owner", Content: "讨论", CreatedAt: now,
		},
		call: negotiation.AICall{
			ID: "call", Task: negotiation.AISummary, Status: negotiation.AISucceeded,
			RequesterID: "owner", PromptMessageID: "message", CreatedAt: now,
		},
		require: negotiation.Requirement{
			ID: "require", MemberID: "owner", Strength: negotiation.Hard,
			Status: negotiation.Active, Text: "预算不超过 500 元",
			Constraint: &negotiation.Constraint{
				Kind:        negotiation.MaxBudgetMinor,
				AmountMinor: pointer(int64(50000)),
			},
		},
		position: negotiation.MemberPosition{
			MemberID: "owner", TargetType: negotiation.CandidateTarget,
			TargetID: "candidate", Stance: negotiation.Support, UpdatedAt: now,
		},
		candidate: negotiation.Candidate{
			ID: "candidate", Name: "西湖", Status: negotiation.CandidateSuggested,
			SourceMessageIDs: []string{"message"}, CreatedBy: "owner", CreatedAt: now,
		},
		proposal: negotiation.PlanProposal{
			ID: "proposal", AuthorID: "owner", Status: negotiation.ProposalPending,
			Source: negotiation.MemberProposal, Plan: draft,
			ConfirmedAssumptions: []string{}, Problems: []string{},
			CreatedAt: now, UpdatedAt: now,
		},
	}
	return service, draft, now
}

func pointer[T any](value T) *T { return &value }

func loadPlanDraft(t *testing.T) plan.Draft {
	t.Helper()
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var draft plan.Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		t.Fatal(err)
	}
	return draft
}

func negotiationHandler(service *testNegotiation, plans SharedPlans) http.Handler {
	return New(Dependencies{
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Users:       &testUsers{},
		Trips:       testTrips{},
		Geo:         &testGeo{},
		SharedPlans: plans,
		Negotiation: service,
	})
}

func TestNegotiationSnapshotCursorProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)
	service, _, _ := negotiationFixture(t)
	handler := negotiationHandler(service, &testSharedPlans{})

	request := httptest.NewRequest(http.MethodGet, "/trips/trip/negotiation?after_cursor=3", nil)
	request.Header.Set("Authorization", "Bearer valid")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 200 || service.afterCursor != 3 {
		t.Fatalf("snapshot = %d %s", response.Code, response.Body)
	}
	var snapshot generated.NegotiationSnapshot
	decodeResponse(t, response, &snapshot)
	if snapshot.PositionSummaries[0].Undeclared[0] != "owner" {
		t.Fatal("silence was treated as support")
	}
	validateOpenAPIResponse(t, document, "/trips/{id}/negotiation", request, response)

	service.changed = false
	request = httptest.NewRequest(http.MethodGet, "/trips/trip/negotiation?after_cursor=4", nil)
	request.Header.Set("Authorization", "Bearer valid")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("unchanged snapshot = %d %s", response.Code, response.Body)
	}
}

func TestNegotiationMemberWritesProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)
	service, draft, now := negotiationFixture(t)
	handler := negotiationHandler(service, &testSharedPlans{result: sharedplan.State{
		TripID: "trip", Revision: 3, Plan: draft,
		Confirmed: []string{}, EditorID: "owner", UpdatedAt: now,
	}})
	encode := mustJSON(t)
	for _, tc := range []struct {
		method, path, spec, body string
		status                   int
	}{
		{http.MethodPost, "/trips/trip/discussion/messages", "/trips/{id}/discussion/messages", `{"content":"支持西湖","reference_type":"candidate","reference_id":"candidate"}`, 201},
		{http.MethodPost, "/trips/trip/requirements", "/trips/{id}/requirements", encode(map[string]any{
			"text": "预算不超过 500 元", "strength": "hard",
			"constraint": map[string]any{"kind": "max_budget_minor", "amount_minor": 50000},
		}), 201},
		{http.MethodPut, "/trips/trip/positions", "/trips/{id}/positions", `{"target_type":"candidate","target_id":"candidate","stance":"support"}`, 200},
		{http.MethodPost, "/trips/trip/candidates", "/trips/{id}/candidates", `{"name":"西湖","source_message_ids":["message"]}`, 201},
		{http.MethodPut, "/trips/trip/candidates/candidate", "/trips/{id}/candidates/{candidate_id}", `{"outcome":"rejected","reason":"不是这个西湖"}`, 200},
		{http.MethodPost, "/trips/trip/plan-proposals", "/trips/{id}/plan-proposals", encode(map[string]any{
			"plan": draft, "confirmed_assumptions": []string{},
		}), 201},
		{http.MethodPost, "/trips/trip/plan-proposals/proposal/confirm", "/trips/{id}/plan-proposals/{proposal_id}/confirm", `{}`, 200},
		{http.MethodPost, "/trips/trip/plan-proposals/proposal/apply", "/trips/{id}/plan-proposals/{proposal_id}/apply", `{"revision":2}`, 200},
		{http.MethodPost, "/trips/trip/plan-proposals/proposal/withdraw", "/trips/{id}/plan-proposals/{proposal_id}/withdraw", `{}`, 204},
		{http.MethodDelete, "/trips/trip/requirements/require", "/trips/{id}/requirements/{requirement_id}", "", 204},
	} {
		request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		request.Header.Set("Authorization", "Bearer valid")
		if tc.body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, response.Code, response.Body)
		}
		if tc.status != http.StatusNoContent {
			validateOpenAPIResponse(t, document, tc.spec, request, response)
		}
	}
	if service.messageInput == nil || service.messageInput.Type != negotiation.CandidateReference ||
		service.positionInput.Stance != negotiation.Support ||
		service.resolveInput.Outcome != "rejected" ||
		!reflect.DeepEqual(service.candidateInput.SourceMessageIDs, []string{"message"}) ||
		service.appliedRevision != 2 {
		t.Fatal("request conversion lost member action")
	}
	if service.requirementIn.Constraint == nil ||
		*service.requirementIn.Constraint.AmountMinor != 50000 {
		t.Fatal("requirement conversion lost structured constraint")
	}
}

func TestNegotiationAIProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)
	service, _, _ := negotiationFixture(t)
	handler := negotiationHandler(service, &testSharedPlans{})
	for _, tc := range []struct {
		path, spec, body string
		status           int
	}{
		{"/trips/trip/discussion/ai", "/trips/{id}/discussion/ai", `{"task":"summary","prompt":"总结"}`, 200},
		{"/trips/trip/assistant/plan", "/trips/{id}/assistant/plan", `{"instruction":"改为更轻松的安排"}`, 200},
	} {
		request := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		request.Header.Set("Authorization", "Bearer valid")
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Fatalf("%s = %d %s", tc.path, response.Code, response.Body)
		}
		validateOpenAPIResponse(t, document, tc.spec, request, response)
	}

	request := httptest.NewRequest(http.MethodPost, "/trips/trip/assistant/plan", strings.NewReader(`{"instruction":"把市场挪到中午","base_proposal_id":"draft-1"}`))
	request.Header.Set("Authorization", "Bearer valid")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("assistant with base draft = %d %s", response.Code, response.Body)
	}
	if service.assistBase != "draft-1" || service.assistInstruction != "把市场挪到中午" {
		t.Fatalf("assist input = %q base=%q", service.assistInstruction, service.assistBase)
	}
}

func TestAssistantPlanReportsNoChangeAsConflict(t *testing.T) {
	service, _, _ := negotiationFixture(t)
	service.err = fault.Conflict
	handler := negotiationHandler(service, &testSharedPlans{})
	request := httptest.NewRequest(
		http.MethodPost, "/trips/trip/assistant/plan",
		strings.NewReader(`{"instruction":"把白色恋人公园换成附近别的景点"}`),
	)
	request.Header.Set("Authorization", "Bearer valid")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("assistant no-change = %d %s", response.Code, response.Body)
	}
	if !strings.Contains(response.Body.String(), `"conflict"`) {
		t.Fatal(response.Body.String())
	}
}

func TestNegotiationRejectsIncompleteReferenceBeforeService(t *testing.T) {
	service, _, _ := negotiationFixture(t)
	handler := negotiationHandler(service, &testSharedPlans{})
	request := httptest.NewRequest(
		http.MethodPost, "/trips/trip/discussion/messages",
		strings.NewReader(`{"content":"x","reference_type":"candidate"}`),
	)
	request.Header.Set("Authorization", "Bearer valid")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 422 || service.messageInput != nil {
		t.Fatalf("incomplete reference = %d %s", response.Code, response.Body)
	}
}

func TestNegotiationProviderErrorsMapWithoutLeaking(t *testing.T) {
	service, _, _ := negotiationFixture(t)
	service.err = errors.New("supplier secret")
	handler := negotiationHandler(service, &testSharedPlans{})
	request := httptest.NewRequest(http.MethodGet, "/trips/trip/negotiation", nil)
	request.Header.Set("Authorization", "Bearer valid")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 500 || strings.Contains(response.Body.String(), "secret") {
		t.Fatal(response.Code, response.Body)
	}
	if !strings.Contains(response.Body.String(), `"internal_server_error"`) {
		t.Fatal(response.Body.String())
	}
}

func mustJSON(t *testing.T) func(any) string {
	t.Helper()
	return func(value any) string {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func decodeResponse(t *testing.T, response *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
		t.Fatal(err)
	}
}
