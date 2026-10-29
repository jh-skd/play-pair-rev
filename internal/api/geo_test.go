package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
)

type testGeo struct {
	searchCalls, routeCalls int
	routeError              error
}

func (service *testGeo) Search(_ context.Context, query, city string) ([]geo.Place, error) {
	service.searchCalls++
	if query != "West Lake" || city != "Hangzhou" {
		return nil, fault.Invalid
	}
	return []geo.Place{{ID: "poi", Name: "West Lake", Address: "Hangzhou", Coordinate: geo.Coordinate{Longitude: 120, Latitude: 30}, Source: "amap"}}, nil
}
func (service *testGeo) Place(_ context.Context, id string) (geo.Place, error) {
	return geo.Place{ID: id, Name: "West Lake", Coordinate: geo.Coordinate{Longitude: 120, Latitude: 30}, Source: "amap"}, nil
}
func (service *testGeo) Walk(_ context.Context, origin, destination geo.Coordinate) (geo.Route, error) {
	service.routeCalls++
	if service.routeError != nil {
		return geo.Route{}, service.routeError
	}
	return geo.Route{Origin: origin, Destination: destination, Mode: "walking", DistanceMeters: 450, DurationSeconds: 300, Source: "amap"}, nil
}

func TestGeoHTTPProtocol(t *testing.T) {
	service := &testGeo{}
	handler := New(Dependencies{Users: &testUsers{}, Trips: testTrips{}, Geo: service, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	for _, test := range []struct {
		method, path, body, token string
		status                    int
		contains                  string
	}{
		{"GET", "/places?query=West%20Lake&city=Hangzhou", "", "", 401, "unauthenticated"},
		{"GET", "/places?query=West%20Lake&city=Hangzhou", "", "valid", 200, `"id":"poi"`},
		{"GET", "/places?query=West%20Lake", "", "valid", 422, "invalid_input"},
		{"POST", "/routes/walking", `{"origin":{"longitude":120,"latitude":30},"destination":{"longitude":121,"latitude":31}}`, "valid", 200, `"distance_meters":450`},
		{"POST", "/routes/walking", `{"origin":{"longitude":120,"latitude":30},"destination":{"longitude":135.8,"latitude":35}}`, "valid", 422, "invalid_input"},
		{"POST", "/routes/walking", `{"origin":{"longitude":120,"latitude":30},"destination":{"longitude":121,"latitude":31},"extra":1}`, "valid", 400, "invalid_json"},
	} {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		if test.token != "" {
			request.Header.Set("Authorization", "Bearer "+test.token)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.contains) {
			t.Fatalf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
	if service.searchCalls != 1 || service.routeCalls != 1 {
		t.Fatalf("provider calls = %d, %d", service.searchCalls, service.routeCalls)
	}
	service.routeError = fault.NotFound
	request := httptest.NewRequest(http.MethodPost, "/routes/walking", strings.NewReader(`{"origin":{"longitude":120,"latitude":30},"destination":{"longitude":121,"latitude":31}}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer valid")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 404 || !strings.Contains(response.Body.String(), "not_found") {
		t.Fatal(response.Code, response.Body.String())
	}
	service.routeError = errors.New("supplier secret: dependency down")
	request = httptest.NewRequest(http.MethodPost, "/routes/walking", strings.NewReader(`{"origin":{"longitude":120,"latitude":30},"destination":{"longitude":121,"latitude":31}}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer valid")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 500 || strings.Contains(response.Body.String(), "supplier secret") {
		t.Fatal(response.Code, response.Body.String())
	}
}
