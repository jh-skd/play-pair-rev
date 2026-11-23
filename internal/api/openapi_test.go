package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/media"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/places"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/tripimages"
	"github.com/Jason-skd/play-pair-rev/internal/tripplaces"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/Jason-skd/play-pair-rev/internal/weather"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/gin-gonic/gin"
)

func loadOpenAPI(t *testing.T) (*openapi3.T, string) {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve OpenAPI test path")
	}
	path := filepath.Join(filepath.Dir(filename), "../../api/openapi.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = false
	document, err := loader.LoadFromData(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := document.Validate(loader.Context); err != nil {
		t.Fatal(err)
	}
	return document, string(data)
}

func openAPIHandler(planningService Planning, ready ReadinessChecker) http.Handler {
	gin.SetMode(gin.TestMode)
	if ready == nil {
		ready = readinessFunc(func(context.Context) error { return nil })
	}
	return New(Dependencies{
		Ready:         ready,
		ReadyTimeout:  time.Second,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Users:         &testUsers{},
		Admins:        &testAdmins{},
		Registration:  &testRegistration{},
		Usage:         &testUsage{cfg: usage.Config{}},
		PoW:           &testPoW{},
		Trips:         testTrips{},
		Geo:           geo.New(nil),
		Media:         testMedia{},
		Weather:       testWeather{},
		Places:        testPlaces{},
		TripPlaces:    testTripPlaces{},
		TripImages:    testTripImages{},
		Planning:      planningService,
		Collaboration: &testCollaboration{},
		SharedPlans:   &testSharedPlans{},
		Negotiation:   negotiation.New(nil, nil, nil, time.Second),
	})
}

type testMedia struct{}

func (testMedia) Search(context.Context, media.Query) ([]media.Candidate, error) {
	return nil, nil
}
func (testMedia) Content(context.Context, string) ([]byte, string, error) {
	return nil, "", fault.NotFound
}

type testWeather struct{}

func (testWeather) Forecast(context.Context, string, int) (weather.Forecast, error) {
	return weather.Forecast{}, fault.NotFound
}
func (testWeather) History(context.Context, string, string, string) (weather.Forecast, error) {
	return weather.Forecast{}, fault.NotFound
}

type testPlaces struct{}

func (testPlaces) Search(context.Context, string, string, string, int) ([]places.Place, error) {
	return nil, nil
}

type testTripPlaces struct{}

func (testTripPlaces) List(context.Context, string) ([]tripplaces.Place, error) { return nil, nil }
func (testTripPlaces) Resolve(context.Context, string, string, tripplaces.Input) (tripplaces.Place, error) {
	return tripplaces.Place{}, fault.NotFound
}

type testTripImages struct{}

func (testTripImages) List(context.Context, string) ([]tripimages.Image, error) { return nil, nil }
func (testTripImages) Get(context.Context, string, string) (tripimages.Image, error) {
	return tripimages.Image{}, fault.NotFound
}
func (testTripImages) Resolve(context.Context, string, string, tripimages.Input) (tripimages.Image, error) {
	return tripimages.Image{}, fault.NotFound
}
func (testTripImages) Content(context.Context, string) ([]byte, string, string, error) {
	return nil, "", "", fault.NotFound
}

type testTrips struct{}

func (testTrips) Create(context.Context, string, string) (trip.Trip, error)          { return trip.Trip{}, nil }
func (testTrips) Get(context.Context, string, string) (trip.Trip, error)             { return trip.Trip{}, nil }
func (testTrips) List(context.Context, string, int32, int32) ([]trip.Summary, error) { return nil, nil }
func (testTrips) UpdateIdea(context.Context, string, string, int64, string) (trip.Trip, error) {
	return trip.Trip{}, nil
}
func (testTrips) Pin(context.Context, string, string) error   { return nil }
func (testTrips) Unpin(context.Context, string, string) error { return nil }
func (testTrips) Remove(context.Context, string, string) (trip.Removal, error) {
	return trip.RemovalTrip, nil
}
func (testTrips) Cover(context.Context, string, string) (trip.Cover, error) {
	return trip.Cover{}, fault.NotFound
}
func (testTrips) CoverContent(context.Context, string) (trip.Cover, error) {
	return trip.Cover{}, fault.NotFound
}
func (testTrips) SaveCover(context.Context, string, string, trip.CoverInput) (trip.Cover, error) {
	return trip.Cover{}, nil
}
func (testTrips) DeleteCover(context.Context, string, string) error { return nil }

type testPlanning struct{ result planning.State }

func (p testPlanning) Get(context.Context, string, string) (planning.State, error) {
	return p.result, nil
}
func (testPlanning) Discuss(context.Context, string, string, int64, string, *pow.Proof) (planning.State, error) {
	return planning.State{}, fault.RateLimited
}
func (testPlanning) Confirm(context.Context, string, string, int64, []string) (planning.State, error) {
	return planning.State{}, nil
}
func (testPlanning) Publish(context.Context, string, string, int64) (planning.State, error) {
	return planning.State{}, nil
}

type failedPlanning struct {
	state planning.State
	err   error
}

func (failedPlanning) Get(context.Context, string, string) (planning.State, error) {
	return planning.State{}, nil
}
func (p failedPlanning) Discuss(context.Context, string, string, int64, string, *pow.Proof) (planning.State, error) {
	return p.state, p.err
}
func (failedPlanning) Confirm(context.Context, string, string, int64, []string) (planning.State, error) {
	return planning.State{}, nil
}
func (failedPlanning) Publish(context.Context, string, string, int64) (planning.State, error) {
	return planning.State{}, nil
}

type panicPlanning struct{}

func (panicPlanning) Get(context.Context, string, string) (planning.State, error) {
	return planning.State{}, nil
}
func (panicPlanning) Discuss(context.Context, string, string, int64, string, *pow.Proof) (planning.State, error) {
	panic("planning failed")
}
func (panicPlanning) Confirm(context.Context, string, string, int64, []string) (planning.State, error) {
	return planning.State{}, nil
}
func (panicPlanning) Publish(context.Context, string, string, int64) (planning.State, error) {
	return planning.State{}, nil
}

func TestOpenAPIContract(t *testing.T) {
	document, raw := loadOpenAPI(t)
	if strings.Contains(raw, "x-go-") {
		t.Fatal("canonical OpenAPI contains Go-specific generator extensions")
	}

	handler := openAPIHandler(testPlanning{}, nil)
	router, ok := handler.(*gin.Engine)
	if !ok {
		t.Fatalf("handler type = %T; want *gin.Engine", handler)
	}
	assertRoutesMatch(t, document, router)
	assertSecurityMatches(t, document)
	assertDocumentedResponses(t, document)
}

func assertRoutesMatch(t *testing.T, document *openapi3.T, router *gin.Engine) {
	t.Helper()
	documented := map[string]bool{}
	for path, item := range document.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation != nil {
				documented[method+" "+path] = true
			}
		}
	}
	for _, route := range router.Routes() {
		key := route.Method + " " + openAPIPath(route.Path)
		if !documented[key] {
			t.Errorf("undocumented route: %s", key)
		}
		delete(documented, key)
	}
	if len(documented) != 0 {
		keys := make([]string, 0, len(documented))
		for key := range documented {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		t.Errorf("stale OpenAPI operations: %v", keys)
	}
}

func openAPIPath(path string) string {
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, ":") {
			segments[i] = "{" + strings.TrimPrefix(segment, ":") + "}"
		}
	}
	return strings.Join(segments, "/")
}

func assertSecurityMatches(t *testing.T, document *openapi3.T) {
	t.Helper()
	public := map[string]bool{
		"GET /health":                           true,
		"GET /ready":                            true,
		"POST /users":                           true,
		"POST /sessions":                        true,
		"POST /pow/challenges":                  true,
		"GET /invitations/{token}":              true,
		"GET /media/images/{id}":                true,
		"GET /covers/{public_id}":               true,
		"GET /trip-images/{id}":                 true,
		"GET /media/images":                     false,
		"GET /users/me":                         false,
		"GET /admin/audit":                      false,
		"POST /admin/registration-codes":        false,
		"GET /admin/registration-codes":         false,
		"DELETE /admin/registration-codes/{id}": false,
		"DELETE /sessions/current":              false,
	}
	for path, item := range document.Paths.Map() {
		for method, operation := range item.Operations() {
			key := method + " " + path
			requireAuth := !public[key]
			hasBearer := false
			if operation != nil && operation.Security != nil {
				for _, requirement := range *operation.Security {
					if _, ok := requirement["BearerAuth"]; ok {
						hasBearer = true
					}
				}
			}
			if hasBearer != requireAuth {
				t.Errorf("%s bearer authentication = %t; want %t", key, hasBearer, requireAuth)
			}
		}
	}
}

func assertDocumentedResponses(t *testing.T, document *openapi3.T) {
	t.Helper()
	operationIDs := map[string]string{}
	for path, item := range document.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation == nil || operation.OperationID == "" {
				t.Errorf("%s %s has no operationId", method, path)
				continue
			}
			if previous, ok := operationIDs[operation.OperationID]; ok {
				t.Errorf("operationId %q is used by %s and %s %s", operation.OperationID, previous, method, path)
			}
			operationIDs[operation.OperationID] = method + " " + path

			hasSuccess := false
			for status := range operation.Responses.Map() {
				if status != "default" && strings.HasPrefix(status, "2") {
					hasSuccess = true
				}
			}
			if !hasSuccess {
				t.Errorf("%s %s has no success response", method, path)
			}
		}
	}
}

func TestOpenAPIResponsesMatchHandlers(t *testing.T) {
	document, _ := loadOpenAPI(t)
	tests := []struct {
		name    string
		path    string
		status  int
		body    string
		handler http.Handler
		request *http.Request
	}{
		{
			name:    "health",
			path:    "/health",
			status:  http.StatusOK,
			body:    `{"status":"ok"}`,
			handler: openAPIHandler(testPlanning{}, nil),
			request: httptest.NewRequest(http.MethodGet, "/health", nil),
		},
		{
			name:    "ready",
			path:    "/ready",
			status:  http.StatusOK,
			body:    `{"status":"ready"}`,
			handler: openAPIHandler(testPlanning{}, nil),
			request: httptest.NewRequest(http.MethodGet, "/ready", nil),
		},
		{
			name:   "not ready",
			path:   "/ready",
			status: http.StatusServiceUnavailable,
			body:   `{"status":"not_ready"}`,
			handler: openAPIHandler(testPlanning{}, readinessFunc(func(context.Context) error {
				return errors.New("private database details")
			})),
			request: httptest.NewRequest(http.MethodGet, "/ready", nil),
		},
		{
			name:   "discussion rate limit before save",
			path:   "/trips/{id}/messages",
			status: http.StatusTooManyRequests,
			body:   `{"error":"rate_limited","input_saved":false,"revision":0}`,
			handler: openAPIHandler(failedPlanning{
				state: planning.State{},
				err:   fault.RateLimited,
			}, nil),
			request: discussionRequest(),
		},
		{
			name:   "discussion unavailable after save",
			path:   "/trips/{id}/messages",
			status: http.StatusServiceUnavailable,
			body:   `{"error":"dependency_unavailable","input_saved":true,"revision":3}`,
			handler: openAPIHandler(failedPlanning{
				state: planning.State{Revision: 3},
				err:   fault.Unavailable,
			}, nil),
			request: discussionRequest(),
		},
		{
			name:   "discussion internal failure after save",
			path:   "/trips/{id}/messages",
			status: http.StatusInternalServerError,
			body:   `{"error":"internal_server_error","input_saved":true,"revision":4}`,
			handler: openAPIHandler(failedPlanning{
				state: planning.State{Revision: 4},
				err:   errors.New("database unavailable"),
			}, nil),
			request: discussionRequest(),
		},
		{
			name:   "admin forbidden",
			path:   "/admin/audit",
			status: http.StatusForbidden,
			body:   `{"error":"forbidden"}`,
			handler: New(Dependencies{
				Users:  &roleUsers{role: user.RoleMember},
				Admins: &testAdmins{},
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			}),
			request: adminAuditRequest(),
		},
		{
			name:   "registration code created",
			path:   "/admin/registration-codes",
			status: http.StatusCreated,
			body:   `{"created_at":"2026-10-21T00:00:00Z","created_by":"owner","expires_at":"2026-10-21T00:00:00Z","id":"code","plaintext":"once-only","state":"available"}`,
			handler: New(Dependencies{
				Users:        &roleUsers{role: user.RoleAdmin},
				Admins:       &testAdmins{},
				Registration: &testRegistration{},
				Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
			}),
			request: adminCreateCodeRequest(),
		},
		{
			name:    "discussion panic",
			path:    "/trips/{id}/messages",
			status:  http.StatusInternalServerError,
			body:    `{"error":"internal_server_error"}`,
			handler: openAPIHandler(panicPlanning{}, nil),
			request: discussionRequest(),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			test.handler.ServeHTTP(response, test.request)
			assertResponse(t, response, test.status, test.body)
			validateOpenAPIResponse(t, document, test.path, test.request, response)
		})
	}
}

func discussionRequest() *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/trips/trip/messages", strings.NewReader(
		`{"revision":2,"message":"change the plan"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer valid")
	return request
}

func validateOpenAPIResponse(t *testing.T, document *openapi3.T, path string, request *http.Request, response *httptest.ResponseRecorder) {
	t.Helper()
	pathItem := document.Paths.Value(path)
	if pathItem == nil {
		t.Fatalf("OpenAPI path %s is missing", path)
	}
	operation := pathItem.GetOperation(request.Method)
	if operation == nil {
		t.Fatalf("OpenAPI operation %s %s is missing", request.Method, path)
	}
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request:    request,
			PathParams: map[string]string{"id": "trip"},
			Route: &routers.Route{
				Spec:      document,
				Path:      path,
				PathItem:  pathItem,
				Method:    request.Method,
				Operation: operation,
			},
		},
		Status: response.Code,
		Header: response.Header(),
	}
	input.SetBodyBytes(response.Body.Bytes())
	if err := openapi3filter.ValidateResponse(request.Context(), input); err != nil {
		t.Fatalf("response does not match OpenAPI: %v\nbody: %s", err, response.Body.String())
	}
}

func adminAuditRequest() *http.Request {
	request := httptest.NewRequest(http.MethodGet, "/admin/audit", nil)
	request.Header.Set("Authorization", "Bearer valid")
	return request
}

func adminCreateCodeRequest() *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/admin/registration-codes", nil)
	request.Header.Set("Authorization", "Bearer valid")
	return request
}
