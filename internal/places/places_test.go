package places

import (
	"context"
	"errors"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
)

type fakeProvider struct {
	result []Place
	calls  int
}

func (f *fakeProvider) Search(context.Context, string, string, string, int) ([]Place, error) {
	f.calls++
	return f.result, nil
}

func TestSearchContinuesPastFuzzyCityHit(t *testing.T) {
	cityOnly := &fakeProvider{result: []Place{{
		ID: "open-meteo:1", Name: "郴州市", Address: "郴州市 · 湖南省 · 中国",
		Coordinate: geo.Coordinate{Longitude: 113.03, Latitude: 25.8}, CountryCode: "CN", Source: "open-meteo",
	}}}
	poi := &fakeProvider{result: []Place{{
		ID: "osm:W:2", Name: "郴州西", Address: "郴州西站出发 · 郴州市 · 湖南省 · 中国",
		Coordinate: geo.Coordinate{Longitude: 112.96, Latitude: 25.74}, CountryCode: "CN", Source: "photon",
	}}}
	service, err := New(cityOnly, poi)
	if err != nil {
		t.Fatal(err)
	}
	value, err := service.Search(context.Background(), "郴州西站", "郴州", "CN", 3)
	if err != nil {
		t.Fatal(err)
	}
	if poi.calls != 1 || len(value) < 2 || value[1].ID != "osm:W:2" {
		t.Fatalf("provider chain stopped at a fuzzy city hit: calls=%d value=%+v", poi.calls, value)
	}
}

func TestSearchDoesNotStopAtWrongProvince(t *testing.T) {
	wrong := &fakeProvider{result: []Place{{
		ID: "open-meteo:1", Name: "Jigokudani Monkey Park", Address: "Nagano · Japan",
		Coordinate: geo.Coordinate{Longitude: 138.46, Latitude: 36.73}, CountryCode: "JP", Source: "open-meteo",
	}}}
	right := &fakeProvider{result: []Place{{
		ID: "osm:N:2", Name: "Jigokudani", Address: "Noboribetsu · Hokkaido · Japan",
		Coordinate: geo.Coordinate{Longitude: 141.15, Latitude: 42.5}, CountryCode: "JP", Source: "photon",
	}}}
	service, err := New(wrong, right)
	if err != nil {
		t.Fatal(err)
	}
	value, err := service.Search(context.Background(), "Jigokudani", "Noboribetsu", "JP", 3)
	if err != nil {
		t.Fatal(err)
	}
	if right.calls != 1 || len(value) < 2 || value[1].ID != "osm:N:2" {
		t.Fatalf("wrong-province result stopped the chain: calls=%d value=%+v", right.calls, value)
	}
}

func TestSearchValidatesAndCaches(t *testing.T) {
	provider := &fakeProvider{result: []Place{{ID: "osm:W:1", Name: "东京塔", Coordinate: geo.Coordinate{Longitude: 139.7, Latitude: 35.6}, CountryCode: "JP", Source: "photon"}}}
	service, err := New(provider)
	if err != nil {
		t.Fatal(err)
	}
	value, err := service.Search(context.Background(), "东京塔", "东京", "JP", 5)
	if err != nil || len(value) != 1 {
		t.Fatalf("%+v %v", value, err)
	}
	if _, err := service.Search(context.Background(), "东京塔", "东京", "JP", 5); err != nil || provider.calls != 1 {
		t.Fatalf("cache: calls=%d err=%v", provider.calls, err)
	}
	for _, tc := range []struct {
		query, city, country string
		limit                int
	}{{"", "东京", "JP", 5}, {"东京塔", "东京", "JPN", 5}, {"东京塔", "东京", "JP", 0}} {
		if _, err := service.Search(context.Background(), tc.query, tc.city, tc.country, tc.limit); !errors.Is(err, fault.Invalid) {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
