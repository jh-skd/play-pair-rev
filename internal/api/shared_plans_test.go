package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
)

type testSharedPlans struct {
	result        sharedplan.State
	err           error
	getCalled     bool
	saveCalled    bool
	historyCalled bool
	limit         int32
	before        int64
	actor         string
	tripID        string
	input         sharedplan.SaveInput
}

func (s *testSharedPlans) Get(
	ctx context.Context, actor, tripID string,
) (sharedplan.State, error) {
	s.getCalled = true
	s.actor = actor
	s.tripID = tripID
	return s.result, s.err
}

func (s *testSharedPlans) History(
	ctx context.Context, actor, tripID string, limit int32, before int64,
) ([]sharedplan.State, error) {
	s.historyCalled = true
	s.actor = actor
	s.tripID = tripID
	s.limit = limit
	s.before = before
	return []sharedplan.State{s.result}, s.err
}

func (s *testSharedPlans) Compare(
	context.Context, string, string, int64, int64,
) (sharedplan.Comparison, error) {
	return sharedplan.Comparison{}, s.err
}

func (s *testSharedPlans) Revert(
	context.Context, string, string, int64, int64,
) (sharedplan.State, error) {
	s.saveCalled = true
	return s.result, s.err
}

func (s *testSharedPlans) Save(
	ctx context.Context,
	actor, tripID string,
	input sharedplan.SaveInput,
) (sharedplan.State, error) {
	s.saveCalled = true
	s.actor = actor
	s.tripID = tripID
	s.input = input
	return s.result, s.err
}

func TestGetSharedPlanProtocol(t *testing.T) {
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
		auth   string
		err    error
		status int
		called bool
	}{
		{
			name: "success", auth: "Bearer valid",
			status: 200, called: true,
		},
		{
			name:   "not logged in",
			status: 401,
		},
		{
			name: "trip inaccessible", auth: "Bearer valid",
			err: fault.NotFound, status: 404, called: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &testSharedPlans{
				err: tt.err,
				result: sharedplan.State{
					TripID:    "trip",
					Revision:  8,
					Plan:      draft,
					Confirmed: []string{"budget"},
					EditorID:  "member",
					UpdatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				},
			}
			handler := New(Dependencies{
				Users:       &testUsers{},
				Trips:       testTrips{},
				SharedPlans: service,
				Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			request := httptest.NewRequest("GET", "/trips/trip/shared-plan", nil)
			request.Header.Set("Authorization", tt.auth)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf("expected %d, got %d: %s",
					tt.status, response.Code, response.Body)
			}
			if service.getCalled != tt.called || service.saveCalled {
				t.Fatal("unexpected business-service invocation")
			}
			if service.getCalled &&
				(service.actor != "owner" || service.tripID != "trip") {
				t.Fatal("incorrect actor or trip")
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store header")
			}

			if tt.status == 200 {
				var result generated.SharedPlan
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.TripId != "trip" ||
					result.Revision != 8 ||
					result.Plan.Title != draft.Title ||
					result.EditorId != "member" ||
					!result.UpdatedAt.Equal(service.result.UpdatedAt) {
					t.Fatal("incorrect shared-plan response")
				}
			} else {
				var result generated.ErrorResponse
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				expected := "not_found"
				if tt.status == 401 {
					expected = "unauthenticated"
					if response.Header().Get("WWW-Authenticate") != "Bearer" {
						t.Fatal("missing authentication challenge")
					}
				}
				if string(result.Error) != expected {
					t.Fatalf("unexpected error: %s", result.Error)
				}
			}

			validateOpenAPIResponse(
				t, document, "/trips/{id}/shared-plan", request, response,
			)
		})
	}
}
func TestSaveSharedPlanProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)

	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var draft plan.Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		t.Fatal(err)
	}
	draft.Title = "用户编辑后的计划"

	submitted := generated.SaveSharedPlanRequest{
		Revision:             8,
		Plan:                 contractDraft(draft),
		ConfirmedAssumptions: []string{"budget"},
	}
	body, err := json.Marshal(submitted)
	if err != nil {
		t.Fatal(err)
	}

	// Build requests that violate the required, non-null array contract.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	var planFields map[string]json.RawMessage
	if err := json.Unmarshal(fields["plan"], &planFields); err != nil {
		t.Fatal(err)
	}

	delete(planFields, "unresolved")
	missingPlan, err := json.Marshal(planFields)
	if err != nil {
		t.Fatal(err)
	}
	fields["plan"] = missingPlan
	missingUnresolved, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}

	planFields["unresolved"] = json.RawMessage(`null`)
	nullPlan, err := json.Marshal(planFields)
	if err != nil {
		t.Fatal(err)
	}
	fields["plan"] = nullPlan
	nullUnresolved, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		auth    string
		body    string
		content string
		err     error
		status  int
		code    string
		called  bool
	}{
		{
			name: "success", auth: "Bearer valid",
			body: string(body), content: "application/json",
			status: 200, called: true,
		},
		{
			name: "not logged in",
			body: string(body), content: "application/json",
			status: 401, code: "unauthenticated",
		},
		{
			name: "cannot specify editor", auth: "Bearer valid",
			body: `{"editor_id":"someone-else"}`, content: "application/json",
			status: 400, code: "invalid_json",
		},
		{
			name: "null request", auth: "Bearer valid",
			body: `null`, content: "application/json",
			status: 422, code: "invalid_input",
		},
		{
			name: "null confirmations", auth: "Bearer valid",
			body:    `{"revision":8,"plan":{},"confirmed_assumptions":null}`,
			content: "application/json",
			status:  422, code: "invalid_input",
		},
		{
			name: "wrong content type", auth: "Bearer valid",
			body: string(body), content: "text/plain",
			status: 415, code: "unsupported_media_type",
		},
		{
			name: "stale revision", auth: "Bearer valid",
			body: string(body), content: "application/json",
			err:    fault.Conflict,
			status: 409, code: "conflict", called: true,
		},
		{
			name: "trip inaccessible", auth: "Bearer valid",
			body: string(body), content: "application/json",
			err:    fault.NotFound,
			status: 404, code: "not_found", called: true,
		},
		{
			name: "invalid plan", auth: "Bearer valid",
			body: string(body), content: "application/json",
			err:    fault.Invalid,
			status: 422, code: "invalid_input", called: true,
		},
		{
			name: "missing required plan array", auth: "Bearer valid",
			body: string(missingUnresolved), content: "application/json",
			status: 422, code: "invalid_input",
		},
		{
			name: "null plan array", auth: "Bearer valid",
			body: string(nullUnresolved), content: "application/json",
			status: 422, code: "invalid_input",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &testSharedPlans{
				err: tt.err,
				result: sharedplan.State{
					TripID:    "trip",
					Revision:  9,
					Plan:      draft,
					Confirmed: []string{"budget"},
					EditorID:  "owner",
					UpdatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				},
			}
			handler := New(Dependencies{
				Users:       &testUsers{},
				Trips:       testTrips{},
				SharedPlans: service,
				Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			request := httptest.NewRequest(
				"PUT", "/trips/trip/shared-plan", strings.NewReader(tt.body),
			)
			request.Header.Set("Authorization", tt.auth)
			request.Header.Set("Content-Type", tt.content)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf("expected %d, got %d: %s",
					tt.status, response.Code, response.Body)
			}
			if service.saveCalled != tt.called || service.getCalled {
				t.Fatal("unexpected business-service invocation")
			}
			if service.saveCalled {
				if service.actor != "owner" || service.tripID != "trip" {
					t.Fatal("incorrect actor or trip")
				}
				if service.input.Revision != submitted.Revision ||
					!reflect.DeepEqual(service.input.Confirmed, submitted.ConfirmedAssumptions) ||
					!reflect.DeepEqual(contractDraft(service.input.Plan), submitted.Plan) {
					t.Fatal("request conversion lost or changed plan data")
				}
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store header")
			}

			if tt.status == 200 {
				var result generated.SharedPlan
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.TripId != "trip" ||
					result.Revision != 9 ||
					result.EditorId != "owner" ||
					!reflect.DeepEqual(result.Plan, submitted.Plan) {
					t.Fatal("incorrect saved-plan response")
				}
			} else {
				var result generated.ErrorResponse
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if string(result.Error) != tt.code {
					t.Fatalf("expected %s, got %s", tt.code, result.Error)
				}
				if tt.status == 401 &&
					response.Header().Get("WWW-Authenticate") != "Bearer" {
					t.Fatal("missing authentication challenge")
				}
			}

			validateOpenAPIResponse(
				t, document, "/trips/{id}/shared-plan", request, response,
			)
		})
	}
}
