//go:build integration

package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/api"
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

type m3Generator struct {
	draft plan.Draft
	fail  bool
}

func (g *m3Generator) Discuss(
	_ context.Context, input negotiation.AIRequest,
) (negotiation.DiscussionOutput, error) {
	if g.fail {
		return negotiation.DiscussionOutput{}, fault.Unavailable
	}
	if len(input.Messages) == 0 {
		return negotiation.DiscussionOutput{Reply: "暂无讨论"}, nil
	}
	source := input.Messages[0].ID
	return negotiation.DiscussionOutput{
		Reply: "当前只有成员明确表达的内容被计入。",
		Candidates: []negotiation.ExtractedCandidate{{
			Name: "西湖", SourceMessageIDs: []string{source},
		}},
	}, nil
}

func (g *m3Generator) AssistPlan(
	_ context.Context, input negotiation.PlanAssistantInput,
) (negotiation.PlanAssistantOutput, error) {
	if g.fail {
		return negotiation.PlanAssistantOutput{}, fault.Unavailable
	}
	candidate := input.Plan
	candidate.Title = "AI 整理的杭州一日游"
	return negotiation.PlanAssistantOutput{
		Plan: candidate, ConfirmedAssumptions: append([]string{}, input.ConfirmedAssumptions...),
	}, nil
}

type m3Places struct{}

func (m3Places) Search(context.Context, string, string) ([]geo.Place, error) {
	return nil, nil
}
func (m3Places) Place(_ context.Context, id string) (geo.Place, error) {
	return geo.Place{
		ID: id, Name: "西湖", Address: "杭州市西湖区",
		Coordinate: geo.Coordinate{Longitude: 120.1, Latitude: 30.2}, Source: "amap",
	}, nil
}
func (m3Places) Walk(context.Context, geo.Coordinate, geo.Coordinate) (geo.Route, error) {
	return geo.Route{}, nil
}
func (m3Places) StaticMap(context.Context, geo.MapRequest) (geo.MapImage, error) {
	return geo.MapImage{}, fault.Unavailable
}

func TestM3NegotiationIntegration(t *testing.T) {
	store := m1Store(t)
	users, err := user.New(store)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var draft plan.Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		t.Fatal(err)
	}
	admins, _ := admin.New(store)
	registrations, _ := registration.New(store)
	quotas, _ := usage.New(store)
	proofs, _ := pow.New(store)
	operator, err := users.Register(t.Context(), "m3-operator@example.com", "long-test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admins.Promote(t.Context(), operator.Email, "integration-test"); err != nil {
		t.Fatal(err)
	}
	planner := planning.New(store, &m1Generator{draft: &draft}, time.Second)
	planner.SetQuota(quotas)
	planner.SetPoW(proofs)
	placeService := geo.New(m3Places{})
	generator := &m3Generator{draft: draft}
	negotiator := negotiation.New(store, generator, placeService, time.Second)
	negotiator.SetQuota(quotas)
	negotiator.SetPoW(proofs)
	handler := api.New(api.Dependencies{
		Ready: store, ReadyTimeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Users:  users, Admins: admins, Registration: registrations,
		Usage: quotas, PoW: proofs, RateWindows: store,
		Trips: trip.New(store), Planning: planner, Geo: placeService,
		Collaboration: collaboration.New(store), SharedPlans: sharedplan.New(store),
		Negotiation: negotiator,
	})
	request := integrationRequester(t, handler)
	encode := func(value any) string {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	var operatorSession generated.Session
	request("POST", "/sessions", "", encode(map[string]string{
		"email": operator.Email, "password": "long-test-password",
	}), 201, &operatorSession)
	register := func(email string) generated.Session {
		t.Helper()
		var code struct {
			Plaintext string `json:"plaintext"`
		}
		request("POST", "/admin/registration-codes", operatorSession.Token, "", 201, &code)
		proof := powProof(t, proofs, pow.PurposeRegistration, "", time.Now())
		request("POST", "/users", "", encode(map[string]any{
			"email": email, "password": "long-test-password",
			"registration_code": code.Plaintext,
			"pow":               map[string]string{"nonce": proof.Nonce, "solution": proof.Solution},
		}), 201, nil)
		var session generated.Session
		request("POST", "/sessions", "", encode(map[string]string{
			"email": email, "password": "long-test-password",
		}), 201, &session)
		return session
	}
	owner := register("m3-owner@example.com")
	member := register("m3-member@example.com")
	outsider := register("m3-outsider@example.com")

	var project generated.Trip
	request("POST", "/trips", owner.Token, `{"idea":"两人去杭州"}`, 201, &project)
	base := "/trips/" + project.Id
	var state generated.PlanningState
	request("POST", base+"/messages", owner.Token, encode(map[string]any{
		"revision": project.Revision, "message": "预算 400 元",
	}), 200, &state)
	request("PUT", base+"/assumptions", owner.Token, encode(map[string]any{
		"revision": state.Revision, "assumption_ids": []string{"budget"},
	}), 200, &state)
	request("POST", base+"/plan", owner.Token, encode(map[string]any{
		"revision": state.Revision,
	}), 200, nil)

	var invitation generated.CreatedInvitation
	request("POST", base+"/invitations", owner.Token, `{}`, 201, &invitation)
	request("POST", "/invitations/"+invitation.Token+"/accept", member.Token, `{}`, 200, nil)

	var message generated.DiscussionMessage
	request("POST", base+"/discussion/messages", member.Token,
		`{"content":"我想去西湖"}`, 201, &message)
	request("GET", base+"/negotiation", outsider.Token, "", 404, nil)
	request("POST", base+"/discussion/messages", outsider.Token,
		`{"content":"不应写入"}`, 404, nil)

	var initial generated.SharedPlan
	request("GET", base+"/shared-plan", member.Token, "", 200, &initial)
	var snapshot generated.NegotiationSnapshot
	request("GET", base+"/negotiation", owner.Token, "", 200, &snapshot)
	if len(snapshot.Members) != 2 || len(snapshot.Messages) != 1 {
		t.Fatalf("initial negotiation snapshot = %+v", snapshot)
	}
	request("GET", base+"/negotiation?after_cursor="+encodeInt(snapshot.Cursor),
		owner.Token, "", 204, nil)

	var requirement generated.MemberRequirement
	request("POST", base+"/requirements", member.Token, encode(map[string]any{
		"strength": "hard", "text": "总预算不超过 300 元",
		"constraint": map[string]any{"kind": "max_budget_minor", "amount_minor": 30000},
	}), 201, &requirement)
	request("GET", base+"/negotiation", owner.Token, "", 200, &snapshot)
	if !snapshot.PlanBlocked ||
		len(snapshot.Problems) != 1 ||
		snapshot.Problems[0] != "plan exceeds a member budget requirement" {
		t.Fatalf("hard requirement did not block the current plan: %+v", snapshot)
	}
	request("PUT", base+"/shared-plan", owner.Token, encode(map[string]any{
		"revision": initial.Revision, "plan": initial.Plan,
		"confirmed_assumptions": initial.ConfirmedAssumptions,
	}), 409, nil)

	var candidate generated.PlaceCandidate
	request("POST", base+"/candidates", member.Token, encode(map[string]any{
		"name": "西湖", "source_message_ids": []string{message.Id},
	}), 201, &candidate)
	request("PUT", base+"/candidates/"+candidate.Id, owner.Token, encode(map[string]any{
		"outcome": "resolved", "place_id": "amap-west-lake",
	}), 200, &candidate)
	if candidate.Status != generated.CandidateStatusResolved || candidate.Place == nil {
		t.Fatalf("candidate was not resolved to a real provider place: %+v", candidate)
	}
	request("PUT", base+"/positions", member.Token, encode(map[string]any{
		"target_type": "candidate", "target_id": candidate.Id, "stance": "support",
	}), 200, nil)
	request("GET", base+"/negotiation", owner.Token, "", 200, &snapshot)
	var candidateSummary generated.TargetPositionSummary
	for _, summary := range snapshot.PositionSummaries {
		if summary.TargetId == candidate.Id {
			candidateSummary = summary
		}
	}
	if !reflect.DeepEqual(candidateSummary.Supporters, []string{member.User.Id}) ||
		!reflect.DeepEqual(candidateSummary.Undeclared, []string{owner.User.Id}) {
		t.Fatalf("position summary = %+v", candidateSummary)
	}
	if snapshot.CurrentRevision != initial.Revision {
		t.Fatal("candidate resolution or support changed the shared plan")
	}

	var call generated.AICall
	request("POST", base+"/discussion/ai", owner.Token, encode(map[string]any{
		"task": "summary", "prompt": "总结目前讨论",
	}), 200, &call)
	request("GET", base+"/negotiation", member.Token, "", 200, &snapshot)
	if snapshot.CurrentRevision != initial.Revision ||
		call.Status != generated.AICallStatusSucceeded {
		t.Fatal("AI discussion changed the plan or did not complete")
	}
	if len(snapshot.AiCalls) != 1 || snapshot.AiCalls[0].Status != generated.AICallStatusSucceeded {
		t.Fatal("successful AI call is missing from the snapshot")
	}
	generator.fail = true
	request("POST", base+"/discussion/ai", owner.Token, encode(map[string]any{
		"task": "answer", "prompt": "这次回答会失败",
	}), 503, nil)
	generator.fail = false
	request("GET", base+"/negotiation", member.Token, "", 200, &snapshot)
	if snapshot.CurrentRevision != initial.Revision ||
		len(snapshot.AiCalls) < 2 ||
		snapshot.AiCalls[0].Status != generated.AICallStatusFailed {
		t.Fatal("failed AI call was not retained without changing the plan")
	}

	var aiProposal generated.PlanProposal
	request("POST", base+"/assistant/plan", member.Token, encode(map[string]any{
		"instruction": "只修改标题",
	}), 200, &aiProposal)
	if aiProposal.Status != generated.PlanProposalStatusAwaitingConfirmation {
		t.Fatal(aiProposal.Status)
	}
	request("GET", base+"/negotiation", owner.Token, "", 200, &snapshot)
	for _, proposal := range snapshot.Proposals {
		if proposal.Id == aiProposal.Id {
			t.Fatal("another member saw an unconfirmed private AI proposal")
		}
	}
	request("POST", base+"/plan-proposals/"+aiProposal.Id+"/confirm", member.Token, `{}`, 200, nil)
	request("GET", base+"/negotiation", owner.Token, "", 200, &snapshot)
	found := false
	for _, proposal := range snapshot.Proposals {
		found = found || proposal.Id == aiProposal.Id
	}
	if !found {
		t.Fatal("confirmed proposal was not shared with members")
	}
	request("POST", base+"/plan-proposals/"+aiProposal.Id+"/withdraw", member.Token, `{}`, 204, nil)

	lowerCost := initial.Plan
	lowerCost.Budget.TotalMinor = 29000
	lowerCost.Budget.Items[0].AmountMinor = 9000
	lowerCost.Budget.Items[1].AmountMinor = 20000
	var proposal generated.PlanProposal
	request("POST", base+"/plan-proposals", member.Token, encode(map[string]any{
		"plan": lowerCost, "confirmed_assumptions": initial.ConfirmedAssumptions,
	}), 201, &proposal)
	request("POST", base+"/plan-proposals/"+proposal.Id+"/confirm", owner.Token, `{}`, 409, nil)
	request("POST", base+"/plan-proposals/"+proposal.Id+"/confirm", member.Token, `{}`, 200, &proposal)
	request("PUT", base+"/positions", owner.Token, encode(map[string]any{
		"target_type": "proposal", "target_id": proposal.Id, "stance": "support",
	}), 200, nil)

	var applied generated.SharedPlan
	request("POST", base+"/plan-proposals/"+proposal.Id+"/apply", member.Token, encode(map[string]any{
		"revision": initial.Revision,
	}), 200, &applied)
	if applied.Revision != initial.Revision+1 || applied.Plan.Budget.TotalMinor != 29000 {
		t.Fatalf("proposal apply = %+v", applied)
	}

	var comparison generated.VersionComparison
	request("GET", base+"/shared-plan/compare?from_revision="+encodeInt(initial.Revision)+
		"&to_revision="+encodeInt(applied.Revision), member.Token, "", 200, &comparison)
	if len(comparison.Differences) == 0 {
		t.Fatal("version comparison returned no changes")
	}
	request("POST", base+"/shared-plan/revert", member.Token, encode(map[string]any{
		"revision": applied.Revision, "target_revision": initial.Revision,
	}), 409, nil)
	request("DELETE", base+"/requirements/"+requirement.Id, member.Token, "", 204, nil)
	var reverted generated.SharedPlan
	request("POST", base+"/shared-plan/revert", member.Token, encode(map[string]any{
		"revision": applied.Revision, "target_revision": initial.Revision,
	}), 200, &reverted)
	if reverted.Revision != applied.Revision+1 ||
		reverted.Plan.Budget.TotalMinor != initial.Plan.Budget.TotalMinor {
		t.Fatalf("revert = %+v", reverted)
	}
}

func encodeInt(value int64) string {
	data, _ := json.Marshal(value)
	return string(data)
}
