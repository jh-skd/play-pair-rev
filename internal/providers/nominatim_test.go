package providers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func TestNominatimSearchParsesAndFilters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Fatal("missing user agent")
		}
		q := r.URL.Query().Get("q")
		if !strings.Contains(q, "British Museum") || !strings.Contains(q, "London") {
			t.Fatalf("query = %q", q)
		}
		_, _ = w.Write([]byte(`[
			{"osm_type":"W","osm_id":1,"lat":"51.5193","lon":"-0.1267","display_name":"British Museum, Great Russell Street, London, England, United Kingdom","type":"museum","address":{"road":"Great Russell Street","city":"London","state":"England","country":"United Kingdom","country_code":"gb"}},
			{"osm_type":"W","osm_id":2,"lat":"40.0","lon":"-74.0","display_name":"British Museum, New York, United States","type":"museum","address":{"city":"New York","country":"United States","country_code":"us"}}
		]`))
	}))
	defer server.Close()
	provider := NewNominatim(server.Client())
	provider.endpoint = server.URL
	provider.minInterval = 0
	result, err := provider.Search(context.Background(), "British Museum", "London", "GB", 3)
	if err != nil || len(result) != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if result[0].Name != "British Museum" || result[0].CountryCode != "GB" || result[0].Coordinate.Latitude != 51.5193 {
		t.Fatalf("place = %+v", result[0])
	}
	if !strings.Contains(result[0].Address, "Great Russell Street") {
		t.Fatalf("address = %q", result[0].Address)
	}
}

func TestNominatimDropsIrrelevantNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
			{"osm_type":"N","osm_id":1,"lat":"35.1","lon":"136.1","display_name":"東近江市立聖徳中学校, 滋賀県, 日本","type":"school","address":{"country_code":"jp"}}
		]`))
	}))
	defer server.Close()
	provider := NewNominatim(server.Client())
	provider.endpoint = server.URL
	provider.minInterval = 0
	result, err := provider.Search(context.Background(), "小东江", "资兴", "CN", 3)
	if err != nil || len(result) != 0 {
		t.Fatalf("result = %+v, %v", result, err)
	}
}

func TestNominatimHonorsCancellationWhileRateLimited(t *testing.T) {
	provider := NewNominatim(nil)
	provider.minInterval = time.Minute
	provider.last = time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.Search(ctx, "British Museum", "", "GB", 1); !errors.Is(err, fault.Unavailable) {
		t.Fatalf("error = %v", err)
	}
}
