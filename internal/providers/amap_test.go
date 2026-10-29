package providers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
)

func TestAmapSearchAndWalk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "secret" {
			t.Error("missing server-side key")
		}
		switch r.URL.Path {
		case "/v3/place/text":
			if r.URL.Query().Get("city") != "Hangzhou" || r.URL.Query().Get("keywords") != "West Lake" || r.URL.Query().Get("citylimit") != "true" {
				t.Error("unexpected lookup")
			}
			_, _ = w.Write([]byte(`{"status":"1","pois":[{"id":"poi-1","name":"West Lake","address":"Hangzhou","location":"120.100000,30.200000"},{"id":"bad","name":"wrong","location":"oops"}]}`))
		case "/v3/direction/walking":
			if r.URL.Query().Get("origin") != "120.100000,30.200000" {
				t.Error("incorrect origin")
			}
			_, _ = w.Write([]byte(`{"status":"1","route":{"paths":[{"distance":"350","duration":"290"}]}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	provider := NewAmap("secret", server.Client())
	provider.endpoint = server.URL
	places, err := provider.Search(context.Background(), "West Lake", "Hangzhou")
	if err != nil || len(places) != 1 || places[0].ID != "poi-1" || places[0].Source != "amap" {
		t.Fatalf("places = %+v, %v", places, err)
	}
	route, err := provider.Walk(context.Background(), places[0].Coordinate, geo.Coordinate{Longitude: 120.11, Latitude: 30.21})
	if err != nil || route.DistanceMeters != 350 || route.DurationSeconds != 290 || route.Mode != "walking" {
		t.Fatalf("route = %+v, %v", route, err)
	}
}

func TestAmapFailureNeverInventsResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "walking") {
			_, _ = w.Write([]byte(`{"status":"1","route":{"paths":[]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"0","infocode":"10003"}`))
	}))
	defer server.Close()
	provider := NewAmap("secret", server.Client())
	provider.endpoint = server.URL
	if places, err := provider.Search(context.Background(), "x", "y"); places != nil || !errors.Is(err, fault.QuotaExceeded) {
		t.Fatalf("places = %+v, %v", places, err)
	}
	_, err := provider.Walk(context.Background(), geo.Coordinate{Longitude: 120, Latitude: 30}, geo.Coordinate{Longitude: 121, Latitude: 31})
	if !errors.Is(err, fault.NotFound) {
		t.Fatalf("no route = %v", err)
	}
	provider.key = ""
	if _, err := provider.Search(context.Background(), "x", "y"); !errors.Is(err, fault.Unavailable) {
		t.Fatalf("missing key = %v", err)
	}
}

func TestAmapPlaceLooksUpAProviderID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/place/detail" || r.URL.Query().Get("id") != "poi-1" {
			t.Errorf("unexpected detail lookup %s?%s", r.URL.Path, r.URL.RawQuery)
			return
		}
		_, _ = w.Write([]byte(`{"status":"1","pois":[{"id":"poi-1","name":"西湖","address":"杭州","location":"120.100000,30.200000"}]}`))
	}))
	defer server.Close()
	provider := NewAmap("secret", server.Client())
	provider.endpoint = server.URL

	place, err := provider.Place(context.Background(), "poi-1")
	if err != nil || place.ID != "poi-1" || place.Name != "西湖" || place.Source != "amap" {
		t.Fatalf("place = %+v, %v", place, err)
	}
}
