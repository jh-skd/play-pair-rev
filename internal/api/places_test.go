package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/places"
)

type globalPlacesStub struct{ calls int }

func (stub *globalPlacesStub) Search(_ context.Context, query, city, country string, _ int) ([]places.Place, error) {
	stub.calls++
	return []places.Place{{
		ID: "osm:W:1", Name: query, Address: city,
		Coordinate:  geo.Coordinate{Longitude: 139.7, Latitude: 35.6},
		CountryCode: country, Source: "photon",
	}}, nil
}

func TestGlobalPlacesAllowsOneMapLoadAndKeepsTheLimit(t *testing.T) {
	provider := &globalPlacesStub{}
	rates := &testRateWindows{counts: map[string]int{}}
	handler := New(Dependencies{
		Users: &testUsers{}, Trips: testTrips{}, Places: provider, RateWindows: rates,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	call := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/places/global?query=Sensoji&city=Tokyo&country=JP&limit=3", nil)
		request.Header.Set("Authorization", "Bearer valid")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	for i := 0; i < 300; i++ {
		if response := call(); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"country_code":"JP"`) {
			t.Fatalf("request %d = %d %s", i+1, response.Code, response.Body.String())
		}
	}
	if response := call(); response.Code != http.StatusTooManyRequests {
		t.Fatalf("request 301 = %d %s", response.Code, response.Body.String())
	}
	if provider.calls != 300 {
		t.Fatalf("provider calls = %d", provider.calls)
	}
}
