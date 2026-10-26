package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
)

func TestSharedPlanHistoryProtocol(t *testing.T) {
	document, _ := loadOpenAPI(t)
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var draft plan.Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, query, auth string
		err               error
		status            int
		called            bool
		limit             int32
		before            int64
	}{
		{name: "default page", auth: "Bearer valid", status: 200, called: true, limit: 20},
		{name: "older page", query: "?limit=1&before_revision=10", auth: "Bearer valid", status: 200, called: true, limit: 1, before: 10},
		{name: "not logged in", status: 401},
		{name: "missing trip or membership", auth: "Bearer valid", err: fault.NotFound, status: 404, called: true, limit: 20},
		{name: "noninteger limit", query: "?limit=bad", auth: "Bearer valid", status: 422},
		{name: "overflow cursor", query: "?before_revision=9223372036854775808", auth: "Bearer valid", status: 422},
		{name: "invalid page range", query: "?limit=0", auth: "Bearer valid", err: fault.Invalid, status: 422, called: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			service := &testSharedPlans{
				err: tt.err,
				result: sharedplan.State{
					TripID: "trip", Revision: 8, Plan: draft,
					Confirmed: []string{"budget"}, EditorID: "member",
					UpdatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				},
			}
			handler := New(Dependencies{
				Users: &testUsers{}, Trips: testTrips{}, SharedPlans: service,
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			})
			request := httptest.NewRequest("GET", "/trips/trip/shared-plan/history"+tt.query, nil)
			request.Header.Set("Authorization", tt.auth)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tt.status {
				t.Fatalf("expected %d, got %d: %s", tt.status, response.Code, response.Body)
			}
			if service.historyCalled != tt.called || service.getCalled || service.saveCalled {
				t.Fatal("unexpected business-service invocation")
			}
			if tt.called && (service.actor != "owner" || service.tripID != "trip" ||
				service.limit != tt.limit || service.before != tt.before) {
				t.Fatal("incorrect actor, trip or pagination")
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store header")
			}
			if tt.status == 200 {
				var result generated.SharedPlanHistory
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if len(result.Revisions) != 1 || !reflect.DeepEqual(result.Revisions[0], contractSharedPlan(service.result)) {
					t.Fatal("history conversion lost snapshot content or edit metadata")
				}
			}
			validateOpenAPIResponse(t, document, "/trips/{id}/shared-plan/history", request, response)
		})
	}
}
