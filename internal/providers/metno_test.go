package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestGeocodeCandidates(t *testing.T) {
	for query, want := range map[string]string{
		"佛山顺德大良": "Foshan",
		"佛山":     "Foshan",
		"京都（岚山）": "Kyoto",
		"大阪":     "Osaka",
	} {
		if candidates := geocodeCandidates(query); !slices.Contains(candidates, want) {
			t.Fatalf("%s -> %v missing %s", query, candidates, want)
		}
	}
}

func TestMETNorwayHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/geo":
			_, _ = w.Write([]byte(`{"results":[{"name":"東京","latitude":35.6895,"longitude":139.6917,"timezone":"Asia/Tokyo"}]}`))
		case "/archive":
			if r.URL.Query().Get("start_date") != "2026-01-12" || r.URL.Query().Get("end_date") != "2026-01-13" {
				t.Fatalf("unexpected archive range: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"daily":{"time":["2026-01-12","2026-01-13"],"weather_code":[0,61],"temperature_2m_max":[10.2,8.4],"temperature_2m_min":[2.1,1.2],"precipitation_sum":[0,5.4]}}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	provider := NewMETNorway(server.Client())
	provider.geoEndpoint = server.URL + "/geo"
	provider.archiveEndpoint = server.URL + "/archive"
	value, err := provider.History(context.Background(), "东京", "2027-01-12", "2027-01-13")
	if err != nil || !value.Reference || len(value.Days) != 2 || value.Days[0].TextDay != "晴" || value.Days[1].TextDay != "雨" {
		t.Fatalf("%+v %v", value, err)
	}
	if value.Days[0].Date != "2027-01-12" || value.Days[1].Precip != 5.4 {
		t.Fatalf("unexpected days: %+v", value.Days)
	}
}

func TestMETNorwayForecast(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/geo":
			if r.URL.Query().Get("name") != "Tokyo" {
				t.Fatalf("unexpected geo query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"results":[{"name":"東京","latitude":35.6895,"longitude":139.6917,"timezone":"Asia/Tokyo"}]}`))
		case "/forecast":
			if r.Header.Get("User-Agent") == "" {
				t.Fatal("missing user agent")
			}
			_, _ = w.Write([]byte(`{"properties":{"timeseries":[
				{"time":"2026-12-01T00:00:00Z","data":{"instant":{"details":{"air_temperature":8.2}},"next_6_hours":{"summary":{"symbol_code":"clearsky_day"},"details":{"precipitation_amount":0}}}},
				{"time":"2026-12-01T12:00:00Z","data":{"instant":{"details":{"air_temperature":15.4}},"next_6_hours":{"summary":{"symbol_code":"partlycloudy_day"},"details":{"precipitation_amount":0.4}}}},
				{"time":"2026-12-02T00:00:00Z","data":{"instant":{"details":{"air_temperature":7.1}},"next_6_hours":{"summary":{"symbol_code":"rain"},"details":{"precipitation_amount":2.2}}}}
			]}}`))
		case "/wttr/35.6895,139.6917":
			_, _ = w.Write([]byte(`{"weather":[{"date":"2026-12-01","hourly":[{"chanceofrain":"20"},{"chanceofrain":"45"}]}]}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	provider := NewMETNorway(server.Client())
	provider.geoEndpoint = server.URL + "/geo"
	provider.forecastEndpoint = server.URL + "/forecast"
	provider.probabilityEndpoint = server.URL + "/wttr"
	value, err := provider.Forecast(context.Background(), "Tokyo", 2)
	if err != nil || value.Location != "東京" || len(value.Days) != 2 {
		t.Fatalf("%+v %v", value, err)
	}
	if value.Days[0].Date != "2026-12-01" || value.Days[0].TempMax != 15 || value.Days[0].TempMin != 8 || !value.Days[0].ProbabilityKnown || value.Days[0].Probability != 45 {
		t.Fatalf("unexpected first day: %+v", value.Days[0])
	}
	if value.Days[1].TextDay != "雨" || value.Days[1].ProbabilityKnown || value.Days[1].Precip != 2.2 {
		t.Fatalf("unexpected second day: %+v", value.Days[1])
	}
}
