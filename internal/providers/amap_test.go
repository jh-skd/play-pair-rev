package providers

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestAmapStaticMapReturnsPNG(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewGray(image.Rect(0, 0, 640, 360))); err != nil {
		t.Fatal(err)
	}
	pngData := encoded.Bytes()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/staticmap" {
			t.Errorf("path = %s", r.URL.Path)
		}
		for name, want := range map[string]string{
			"key":      "secret",
			"location": "120.100000,30.200000",
			"zoom":     "13",
			"size":     "640*360",
			"scale":    "1",
			"markers":  "mid,,1:120.100000,30.200000|mid,,2:120.300000,30.400000",
		} {
			if got := r.URL.Query().Get(name); got != want {
				t.Errorf("%s = %q; want %q", name, got, want)
			}
		}
		w.Header().Set("Content-Type", "image/png;charset=UTF-8")
		_, _ = w.Write(pngData)
	}))
	defer server.Close()
	provider := NewAmap("secret", server.Client())
	provider.endpoint = server.URL

	image, err := provider.StaticMap(context.Background(), geo.MapRequest{
		Center: geo.Coordinate{Longitude: 120.1, Latitude: 30.2},
		Zoom:   13,
		Width:  640,
		Height: 360,
		Markers: []geo.MapMarker{
			{Coordinate: geo.Coordinate{Longitude: 120.1, Latitude: 30.2}, Label: "1"},
			{Coordinate: geo.Coordinate{Longitude: 120.3, Latitude: 30.4}, Label: "2"},
		},
	})
	if err != nil || !bytes.Equal(image.Data, pngData) {
		t.Fatalf("image = %q, %v", image.Data, err)
	}
}

func TestAmapStaticMapMapsSupplierQuotaError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"0","info":"DAILY_QUERY_OVER_LIMIT","infocode":"10003"}`))
	}))
	defer server.Close()
	provider := NewAmap("secret", server.Client())
	provider.endpoint = server.URL

	_, err := provider.StaticMap(context.Background(), geo.MapRequest{
		Center: geo.Coordinate{Longitude: 120.1, Latitude: 30.2},
		Zoom:   13,
		Width:  640,
		Height: 360,
	})
	if !errors.Is(err, fault.QuotaExceeded) {
		t.Fatalf("error = %v", err)
	}
}

func TestAmapStaticMapRejectsUnexpectedResponses(t *testing.T) {
	request := geo.MapRequest{
		Center: geo.Coordinate{Longitude: 120.1, Latitude: 30.2},
		Zoom:   13,
		Width:  640,
		Height: 360,
	}
	for name, test := range map[string]struct {
		status      int
		contentType string
		body        []byte
		want        error
	}{
		"rate limited": {
			status: http.StatusTooManyRequests, contentType: "application/json",
			body: []byte(`{"status":"0"}`), want: fault.RateLimited,
		},
		"html": {
			status: http.StatusOK, contentType: "text/html",
			body: []byte("<html>broken</html>"), want: fault.Unavailable,
		},
		"malformed json": {
			status: http.StatusOK, contentType: "application/json",
			body: []byte(`{`), want: fault.Unavailable,
		},
		"empty image": {
			status: http.StatusOK, contentType: "image/png",
			want: fault.Unavailable,
		},
		"corrupt image": {
			status: http.StatusOK, contentType: "image/png",
			body: []byte("not a png"), want: fault.Unavailable,
		},
		"oversized image": {
			status: http.StatusOK, contentType: "image/png",
			body: []byte(strings.Repeat("x", maxStaticMapBytes+1)), want: fault.Unavailable,
		},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = w.Write(test.body)
			}))
			defer server.Close()
			provider := NewAmap("secret", server.Client())
			provider.endpoint = server.URL
			if _, err := provider.StaticMap(context.Background(), request); !errors.Is(err, test.want) {
				t.Fatalf("error = %v; want %v", err, test.want)
			}
		})
	}
}

func TestAmapStaticMapPropagatesCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	provider := NewAmap("secret", server.Client())
	provider.endpoint = server.URL
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := provider.StaticMap(ctx, geo.MapRequest{
			Center: geo.Coordinate{Longitude: 120.1, Latitude: 30.2},
			Zoom:   13,
			Width:  640,
			Height: 360,
		})
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("map request did not reach supplier")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, fault.Unavailable) {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled map request did not return")
	}
}
