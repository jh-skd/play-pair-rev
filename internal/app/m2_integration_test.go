//go:build integration

package app

import (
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
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func TestM2APIIntegration(t *testing.T) {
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

	// Prepare the administrator fixture using the existing M1 test pattern.
	operator, err := users.Register(
		t.Context(), "m2-operator@example.com", "long-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admins.Promote(
		t.Context(), operator.Email, "integration-test",
	); err != nil {
		t.Fatal(err)
	}

	planner := planning.New(store, &m1Generator{draft: &draft}, time.Second)
	planner.SetQuota(quotas)
	planner.SetPoW(proofs)

	handler := api.New(api.Dependencies{
		Ready:         store,
		ReadyTimeout:  time.Second,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Users:         users,
		Admins:        admins,
		Registration:  registrations,
		Usage:         quotas,
		PoW:           proofs,
		RateWindows:   store,
		Trips:         trip.New(store),
		Planning:      planner,
		Collaboration: collaboration.New(store),
		SharedPlans:   sharedplan.New(store),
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
		"email":    operator.Email,
		"password": "long-test-password",
	}), 201, &operatorSession)

	register := func(email string) generated.Session {
		t.Helper()

		var code struct {
			Plaintext string `json:"plaintext"`
		}
		request("POST", "/admin/registration-codes",
			operatorSession.Token, "", 201, &code)

		proof := powProof(
			t, proofs, pow.PurposeRegistration, "", time.Now(),
		)
		request("POST", "/users", "", encode(map[string]any{
			"email":             email,
			"password":          "long-test-password",
			"registration_code": code.Plaintext,
			"pow": map[string]string{
				"nonce":    proof.Nonce,
				"solution": proof.Solution,
			},
		}), 201, nil)

		var session generated.Session
		request("POST", "/sessions", "", encode(map[string]string{
			"email":    email,
			"password": "long-test-password",
		}), 201, &session)
		return session
	}
	owner := register("m2-owner@example.com")
	member := register("m2-member@example.com")
	outsider := register("m2-outsider@example.com")

	// The owner creates a trip and publishes V1.
	var project generated.Trip
	request("POST", "/trips", owner.Token,
		`{"idea":"两人去杭州一日游"}`, 201, &project)
	base := "/trips/" + project.Id

	var state generated.PlanningState
	request("POST", base+"/messages", owner.Token, encode(map[string]any{
		"revision": project.Revision,
		"message":  "两人去杭州，预算400元",
	}), 200, &state)
	request("PUT", base+"/assumptions", owner.Token, encode(map[string]any{
		"revision":       state.Revision,
		"assumption_ids": []string{"budget"},
	}), 200, &state)

	var originalV1 generated.PublishedPlan
	request("POST", base+"/plan", owner.Token, encode(map[string]any{
		"revision": state.Revision,
	}), 200, &originalV1)

	// A valid link permits preview, but preview grants no membership.
	var invitation generated.CreatedInvitation
	request("POST", base+"/invitations", owner.Token, `{}`, 201, &invitation)
	invitePath := "/invitations/" + invitation.Token

	var preview generated.InvitationPreview
	request("GET", invitePath, "", "", 200, &preview)
	if preview.TripId != project.Id ||
		!reflect.DeepEqual(preview.Version, originalV1) {
		t.Fatal("invitation preview differs from V1")
	}

	request("GET", base+"/shared-plan", member.Token, "", 404, nil)
	request("POST", invitePath+"/accept", "", `{}`, 401, nil)

	var accepted generated.AcceptInvitationResponse
	request("POST", invitePath+"/accept", member.Token, `{}`, 200, &accepted)
	if accepted.TripId != project.Id {
		t.Fatal("member joined the wrong trip")
	}
	request("POST", invitePath+"/accept", member.Token, `{}`, 200, nil)

	// Membership exposes the trip, but not private M1 discussion.
	var listed generated.TripList
	request("GET", "/trips", member.Token, "", 200, &listed)
	if len(listed.Trips) != 1 || listed.Trips[0].Id != project.Id {
		t.Fatal("joined trip is missing or duplicated")
	}
	var memberTrip generated.Trip
	request("GET", base, member.Token, "", 200, &memberTrip)
	// List responses add pinned/status/summary fields; shared fields must agree.
	summary := listed.Trips[0]
	if summary.Id != memberTrip.Id || summary.Idea != memberTrip.Idea ||
		summary.OwnerId != memberTrip.OwnerId || summary.Revision != memberTrip.Revision ||
		!summary.CreatedAt.Equal(memberTrip.CreatedAt) || summary.Pinned == nil {
		t.Fatal("member trip detail differs from listed metadata")
	}
	request("GET", base+"/planning", member.Token, "", 404, nil)
	request("PUT", base+"/idea", member.Token, encode(map[string]any{
		"revision": memberTrip.Revision, "idea": "成员不能修改原始点子",
	}), 404, nil)
	request("POST", base+"/invitations", member.Token, `{}`, 404, nil)
	request("GET", base+"/shared-plan", outsider.Token, "", 404, nil)
	request("GET", base+"/shared-plan/history", outsider.Token, "", 404, nil)

	var current generated.SharedPlan
	request("GET", base+"/shared-plan", member.Token, "", 200, &current)
	if !reflect.DeepEqual(current.Plan, originalV1.Plan) {
		t.Fatal("initial shared plan differs from V1")
	}

	// The member edits; the owner sees the same saved plan.
	input := generated.SaveSharedPlanRequest{
		Revision:             current.Revision,
		Plan:                 current.Plan,
		ConfirmedAssumptions: current.ConfirmedAssumptions,
	}
	input.Plan.Title = "成员共同编辑后的杭州一日游"
	saveBody := encode(input)

	var saved generated.SharedPlan
	request("PUT", base+"/shared-plan", member.Token, saveBody, 200, &saved)
	if saved.Revision != current.Revision+1 ||
		saved.EditorId != member.User.Id ||
		saved.Plan.Title != input.Plan.Title {
		t.Fatal("incorrect save result")
	}

	var ownerView generated.SharedPlan
	request("GET", base+"/shared-plan", owner.Token, "", 200, &ownerView)
	if !reflect.DeepEqual(ownerView, saved) {
		t.Fatal("owner and member see different shared plans")
	}

	// The same old revision cannot overwrite the successful edit.
	request("PUT", base+"/shared-plan", owner.Token, saveBody, 409, nil)

	var unchangedV1 generated.PublishedPlan
	request("GET", base+"/plan", owner.Token, "", 200, &unchangedV1)
	if !reflect.DeepEqual(unchangedV1, originalV1) {
		t.Fatal("shared editing changed V1")
	}

	var history generated.SharedPlanHistory
	request("GET", base+"/shared-plan/history", member.Token, "", 200, &history)
	if len(history.Revisions) != 2 ||
		!reflect.DeepEqual(history.Revisions[0], saved) ||
		!reflect.DeepEqual(history.Revisions[1], current) {
		t.Fatal("shared-plan history is missing V1 or the saved edit")
	}

	// Only the owner can revoke; existing membership survives revocation.
	revokePath := base + "/invitations/" + invitation.Id
	request("DELETE", revokePath, member.Token, "", 404, nil)
	request("DELETE", revokePath, owner.Token, "", 204, nil)
	request("GET", invitePath, "", "", 404, nil)
	request("POST", invitePath+"/accept", outsider.Token, `{}`, 404, nil)

	var afterRevocation generated.SharedPlan
	request("GET", base+"/shared-plan", member.Token, "", 200, &afterRevocation)
	if !reflect.DeepEqual(afterRevocation, saved) {
		t.Fatal("revoking the link changed membership or plan content")
	}
}
