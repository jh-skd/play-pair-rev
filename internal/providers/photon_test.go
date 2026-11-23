package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPhotonSearchFiltersCountry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" || r.URL.Query().Get("q") == "" {
			t.Fatal("missing user agent or query")
		}
		// Photon answers HTTP 400 for unsupported languages such as zh.
		if r.URL.Query().Has("lang") {
			t.Fatal("unsupported lang parameter")
		}
		_, _ = w.Write([]byte(`{"features":[
			{"properties":{"name":"东京塔","city":"东京","country":"日本","countrycode":"jp","osm_type":"W","osm_id":1},"geometry":{"coordinates":[139.7454,35.6586]}},
			{"properties":{"name":"东京塔","city":"某地","country":"中国","countrycode":"cn","osm_type":"W","osm_id":2},"geometry":{"coordinates":[116.4,39.9]}}
		]}`))
	}))
	defer server.Close()
	provider := NewPhoton(server.Client())
	provider.endpoint = server.URL
	result, err := provider.Search(context.Background(), "东京塔", "东京", "JP", 5)
	if err != nil || len(result) != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	if result[0].Name != "东京塔" || result[0].CountryCode != "JP" || result[0].Coordinate.Latitude != 35.6586 {
		t.Fatalf("unexpected place: %+v", result[0])
	}
}
