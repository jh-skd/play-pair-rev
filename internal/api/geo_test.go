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
	searchCalls, routeCalls, staticMapCalls int
	routeError                              error
	staticMapError                          error
	staticMapRequest                        geo.MapRequest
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

func (service *testGeo) StaticMap(_ context.Context, request geo.MapRequest) (geo.MapImage, error) {
	service.staticMapCalls++
	service.staticMapRequest = request
	if service.staticMapError != nil {
		return geo.MapImage{}, service.staticMapError
	}
	return geo.MapImage{Data: []byte("\x89PNG\r\n\x1a\nmap")}, nil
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

func TestStaticMapHTTPProtocol(t *testing.T) {
	service := &testGeo{}
	handler := New(Dependencies{
		Users: &testUsers{}, Trips: testTrips{}, Geo: service,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	request := httptest.NewRequest(http.MethodPost, "/maps/static", strings.NewReader(
		`{"center":{"longitude":120.1,"latitude":30.2},"zoom":13,"width":640,"height":360,`+
			`"markers":[{"coordinate":{"longitude":120.2,"latitude":30.3},"label":"1"}]}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer valid")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Content-Type") != "image/png" ||
		response.Header().Get("X-Content-Type-Options") != "nosniff" ||
		response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %#v", response.Header())
	}
	if response.Body.String() != "\x89PNG\r\n\x1a\nmap" {
		t.Fatalf("body = %q", response.Body.Bytes())
	}
	if service.staticMapCalls != 1 {
		t.Fatalf("static map calls = %d", service.staticMapCalls)
	}
	got := service.staticMapRequest
	if got.Center != (geo.Coordinate{Longitude: 120.1, Latitude: 30.2}) ||
		got.Zoom != 13 || got.Width != 640 || got.Height != 360 ||
		len(got.Markers) != 1 ||
		got.Markers[0].Coordinate != (geo.Coordinate{Longitude: 120.2, Latitude: 30.3}) ||
		got.Markers[0].Label != "1" {
		t.Fatalf("static map request = %#v", got)
	}
}

func TestStaticMapHTTPErrors(t *testing.T) {
	validBody := `{"center":{"longitude":120.1,"latitude":30.2},"zoom":13,"width":640,"height":360}`
	service := &testGeo{}
	handler := New(Dependencies{
		Users: &testUsers{}, Trips: testTrips{}, Geo: service,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	request := func(body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/maps/static", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	if w := request(validBody, ""); w.Code != http.StatusUnauthorized ||
		w.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("unauthenticated = %d %s", w.Code, w.Body.String())
	}
	invalid := `{"center":{"longitude":120.1,"latitude":30.2},"zoom":13,"width":1024,"height":320}`
	if w := request(invalid, "valid"); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid viewport = %d %s", w.Code, w.Body.String())
	}
	unknown := `{"center":{"longitude":120.1,"latitude":30.2},"zoom":13,"width":640,"height":360,"extra":1}`
	if w := request(unknown, "valid"); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s", w.Code, w.Body.String())
	}
	emptyLabel := `{"center":{"longitude":120.1,"latitude":30.2},"zoom":13,"width":640,"height":360,` +
		`"markers":[{"coordinate":{"longitude":120.2,"latitude":30.3},"label":""}]}`
	if w := request(emptyLabel, "valid"); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty label = %d %s", w.Code, w.Body.String())
	}
	if service.staticMapCalls != 0 {
		t.Fatalf("provider called for rejected input %d times", service.staticMapCalls)
	}
	service.staticMapError = fault.QuotaExceeded
	if w := request(validBody, "valid"); w.Code != http.StatusTooManyRequests ||
		!strings.Contains(w.Body.String(), `"quota_exceeded"`) {
		t.Fatalf("provider quota = %d %s", w.Code, w.Body.String())
	}
}

func TestStaticMapRateLimit(t *testing.T) {
	service := &testGeo{}
	rates := &testRateWindows{counts: map[string]int{}}
	handler := New(Dependencies{
		Users: &testUsers{}, Trips: testTrips{}, Geo: service, RateWindows: rates,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	body := `{"center":{"longitude":120.1,"latitude":30.2},"zoom":13,"width":640,"height":360}`
	for i := 0; i < 31; i++ {
		request := httptest.NewRequest(http.MethodPost, "/maps/static", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer valid")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if i < 30 && response.Code != http.StatusOK {
			t.Fatalf("request %d = %d %s", i, response.Code, response.Body.String())
		}
		if i == 30 && response.Code != http.StatusTooManyRequests {
			t.Fatalf("request 31 = %d %s", response.Code, response.Body.String())
		}
	}
	if service.staticMapCalls != 30 {
		t.Fatalf("static map calls = %d", service.staticMapCalls)
	}
}
