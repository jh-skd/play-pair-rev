package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
)

type testCollaboration struct {
	called             bool
	actor              string
	tripID             string
	err                error
	previewCalled      bool
	previewResult      collaboration.Preview
	previewErr         error
	previewToken       string
	acceptCalled       bool
	acceptUser         string
	acceptToken        string
	acceptTripID       string
	acceptErr          error
	revokeCalled       bool
	revokeActor        string
	revokeTripID       string
	revokeInvitationID string
	revokeErr          error
}

func (s *testCollaboration) Create(
	ctx context.Context, actor, tripID string,
) (collaboration.CreatedInvitation, error) {
	s.called = true
	s.actor = actor
	s.tripID = tripID
	if s.err != nil {
		return collaboration.CreatedInvitation{}, s.err
	}

	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return collaboration.CreatedInvitation{
		Invitation: collaboration.Invitation{
			ID:        "invitation-1",
			TripID:    tripID,
			CreatedBy: actor,
			TokenHash: []byte("internal-hash"),
			CreatedAt: created,
			ExpiresAt: created.Add(7 * 24 * time.Hour),
		},
		Token: "invitation-token",
	}, nil
}
func TestCreateInvitationProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)

	tests := []struct {
		name       string
		auth       string
		body       string
		content    string
		serviceErr error
		status     int
		code       string
		called     bool
	}{
		{
			name: "success",
			auth: "Bearer valid", body: `{}`, content: "application/json",
			status: 201, called: true,
		},
		{
			name: "not logged in",
			body: `{}`, content: "application/json",
			status: 401, code: "unauthenticated",
		},
		{
			name: "cannot specify creator",
			auth: "Bearer valid", body: `{"created_by":"someone-else"}`,
			content: "application/json",
			status:  400, code: "invalid_json",
		},
		{
			name: "null is not an object",
			auth: "Bearer valid", body: `null`, content: "application/json",
			status: 422, code: "invalid_input",
		},
		{
			name: "wrong content type",
			auth: "Bearer valid", body: `{}`, content: "text/plain",
			status: 415, code: "unsupported_media_type",
		},
		{
			name: "trip inaccessible",
			auth: "Bearer valid", body: `{}`, content: "application/json",
			serviceErr: fault.NotFound,
			status:     404, code: "not_found", called: true,
		},
		{
			name: "publication or revision conflict",
			auth: "Bearer valid", body: `{}`, content: "application/json",
			serviceErr: fault.Conflict,
			status:     409, code: "conflict", called: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &testCollaboration{err: tt.serviceErr}
			handler := New(Dependencies{
				Users:         &testUsers{},
				Trips:         testTrips{},
				Collaboration: service,
				Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			request := httptest.NewRequest(
				"POST", "/trips/trip/invitations", strings.NewReader(tt.body),
			)
			request.Header.Set("Authorization", tt.auth)
			request.Header.Set("Content-Type", tt.content)

			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf("expected %d, got %d: %s",
					tt.status, response.Code, response.Body)
			}
			if service.called != tt.called {
				t.Fatal("unexpected business-service invocation")
			}
			if service.called &&
				(service.actor != "owner" || service.tripID != "trip") {
				t.Fatal("incorrect actor or trip passed to business service")
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store header")
			}
			if tt.status == 401 &&
				response.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("missing authentication challenge")
			}

			var body map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tt.status == 201 {
				if len(body) != 5 {
					t.Fatal("unexpected response fields")
				}
				var token string
				if err := json.Unmarshal(body["token"], &token); err != nil {
					t.Fatal(err)
				}
				if token != "invitation-token" {
					t.Fatal("incorrect invitation token")
				}
				if _, exists := body["token_hash"]; exists {
					t.Fatal("internal token hash leaked")
				}
			} else {
				var code string
				if err := json.Unmarshal(body["error"], &code); err != nil {
					t.Fatal(err)
				}
				if code != tt.code {
					t.Fatalf("expected error %q, got %q", tt.code, code)
				}
			}

			validateOpenAPIResponse(
				t, document, "/trips/{id}/invitations", request, response,
			)
		})
	}
}
func (s *testCollaboration) Preview(
	ctx context.Context, token string,
) (collaboration.Preview, error) {
	s.previewCalled = true
	s.previewToken = token
	return s.previewResult, s.previewErr
}
func TestInvitationPreviewProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)

	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var draft plan.Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		err    error
		status int
	}{
		{name: "public preview", status: 200},
		{name: "invalid invitation", err: fault.NotFound, status: 404},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &testCollaboration{
				previewErr: tt.err,
				previewResult: collaboration.Preview{
					TripID: "trip",
					Idea:   "杭州一日游",
					Version: planning.Version{
						Number:      1,
						Draft:       draft,
						Confirmed:   []string{"budget"},
						PublisherID: "owner",
						PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					},
				},
			}
			handler := New(Dependencies{
				Collaboration: service,
				Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			// No login service or Authorization header is supplied.
			request := httptest.NewRequest(
				"GET", "/invitations/preview-token", nil,
			)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf("expected %d, got %d: %s",
					tt.status, response.Code, response.Body)
			}
			if !service.previewCalled || service.previewToken != "preview-token" {
				t.Fatal("preview did not receive the path token")
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store header")
			}

			var body map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tt.status == 200 {
				var tripID string
				if err := json.Unmarshal(body["trip_id"], &tripID); err != nil {
					t.Fatal(err)
				}
				if tripID != "trip" || len(body) != 3 {
					t.Fatal("unexpected preview response")
				}
			} else {
				var code string
				if err := json.Unmarshal(body["error"], &code); err != nil {
					t.Fatal(err)
				}
				if code != "not_found" {
					t.Fatalf("unexpected error: %s", code)
				}
			}

			validateOpenAPIResponse(
				t, document, "/invitations/{token}", request, response,
			)
		})
	}
}

func (s *testCollaboration) Accept(
	ctx context.Context, userID, token string,
) (string, error) {
	s.acceptCalled = true
	s.acceptUser = userID
	s.acceptToken = token
	return s.acceptTripID, s.acceptErr
}
func TestAcceptInvitationProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)

	tests := []struct {
		name       string
		auth       string
		body       string
		content    string
		serviceErr error
		status     int
		code       string
		called     bool
	}{
		{
			name: "success",
			auth: "Bearer valid", body: `{}`, content: "application/json",
			status: 200, called: true,
		},
		{
			name: "not logged in",
			body: `{}`, content: "application/json",
			status: 401, code: "unauthenticated",
		},
		{
			name: "invalid login token",
			auth: "Bearer invalid", body: `{}`, content: "application/json",
			status: 401, code: "unauthenticated",
		},
		{
			name: "cannot specify another user",
			auth: "Bearer valid", body: `{"user_id":"someone-else"}`,
			content: "application/json",
			status:  400, code: "invalid_json",
		},
		{
			name: "null request",
			auth: "Bearer valid", body: `null`, content: "application/json",
			status: 422, code: "invalid_input",
		},
		{
			name: "wrong content type",
			auth: "Bearer valid", body: `{}`, content: "text/plain",
			status: 415, code: "unsupported_media_type",
		},
		{
			name: "invitation unavailable",
			auth: "Bearer valid", body: `{}`, content: "application/json",
			serviceErr: fault.NotFound,
			status:     404, code: "not_found", called: true,
		},
		{
			name: "dependency unavailable",
			auth: "Bearer valid", body: `{}`, content: "application/json",
			serviceErr: fault.Unavailable,
			status:     503, code: "dependency_unavailable", called: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &testCollaboration{
				acceptTripID: "trip",
				acceptErr:    tt.serviceErr,
			}
			handler := New(Dependencies{
				Users:         &testUsers{},
				Trips:         testTrips{},
				Collaboration: service,
				Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			request := httptest.NewRequest(
				"POST",
				"/invitations/invitation-token/accept",
				strings.NewReader(tt.body),
			)
			request.Header.Set("Authorization", tt.auth)
			request.Header.Set("Content-Type", tt.content)

			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf("expected %d, got %d: %s",
					tt.status, response.Code, response.Body)
			}
			if service.acceptCalled != tt.called {
				t.Fatal("unexpected business-service invocation")
			}
			if service.acceptCalled &&
				(service.acceptUser != "owner" ||
					service.acceptToken != "invitation-token") {
				t.Fatal("incorrect user or invitation token")
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store header")
			}
			if tt.status == 401 &&
				response.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("missing authentication challenge")
			}

			var body map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tt.status == 200 {
				var tripID string
				if err := json.Unmarshal(body["trip_id"], &tripID); err != nil {
					t.Fatal(err)
				}
				if tripID != "trip" || len(body) != 1 {
					t.Fatal("unexpected acceptance response")
				}
			} else {
				var code string
				if err := json.Unmarshal(body["error"], &code); err != nil {
					t.Fatal(err)
				}
				if code != tt.code || len(body) != 1 {
					t.Fatalf("unexpected error response: %s", response.Body)
				}
			}

			validateOpenAPIResponse(
				t, document, "/invitations/{token}/accept", request, response,
			)
		})
	}
}
func (s *testCollaboration) Revoke(
	ctx context.Context,
	actor, tripID, invitationID string,
) error {
	s.revokeCalled = true
	s.revokeActor = actor
	s.revokeTripID = tripID
	s.revokeInvitationID = invitationID
	return s.revokeErr
}
func TestRevokeInvitationProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)

	tests := []struct {
		name       string
		auth       string
		serviceErr error
		status     int
		code       string
		called     bool
	}{
		{
			name:   "success",
			auth:   "Bearer valid",
			status: 204, called: true,
		},
		{
			name:   "not logged in",
			status: 401, code: "unauthenticated",
		},
		{
			name:   "invalid login token",
			auth:   "Bearer invalid",
			status: 401, code: "unauthenticated",
		},
		{
			name:       "invitation inaccessible",
			auth:       "Bearer valid",
			serviceErr: fault.NotFound,
			status:     404, code: "not_found", called: true,
		},
		{
			name:       "invalid input",
			auth:       "Bearer valid",
			serviceErr: fault.Invalid,
			status:     422, code: "invalid_input", called: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &testCollaboration{revokeErr: tt.serviceErr}
			handler := New(Dependencies{
				Users:         &testUsers{},
				Trips:         testTrips{},
				Collaboration: service,
				Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			request := httptest.NewRequest(
				"DELETE",
				"/trips/trip/invitations/invitation-1",
				nil,
			)
			request.Header.Set("Authorization", tt.auth)

			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf("expected %d, got %d: %s",
					tt.status, response.Code, response.Body)
			}
			if service.revokeCalled != tt.called {
				t.Fatal("unexpected business-service invocation")
			}
			if service.revokeCalled &&
				(service.revokeActor != "owner" ||
					service.revokeTripID != "trip" ||
					service.revokeInvitationID != "invitation-1") {
				t.Fatal("incorrect actor, trip, or invitation ID")
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store header")
			}

			if tt.status == 204 {
				if response.Body.Len() != 0 {
					t.Fatal("204 response must not contain a body")
				}
			} else {
				if tt.status == 401 &&
					response.Header().Get("WWW-Authenticate") != "Bearer" {
					t.Fatal("missing authentication challenge")
				}

				var body map[string]json.RawMessage
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				var code string
				if err := json.Unmarshal(body["error"], &code); err != nil {
					t.Fatal(err)
				}
				if code != tt.code || len(body) != 1 {
					t.Fatalf("unexpected error response: %s", response.Body)
				}
			}

			validateOpenAPIResponse(
				t,
				document,
				"/trips/{id}/invitations/{invitation_id}",
				request,
				response,
			)
		})
	}
}
