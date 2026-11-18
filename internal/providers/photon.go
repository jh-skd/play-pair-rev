package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/places"
)

const photonEndpoint = "https://photon.komoot.io/api/"
const photonUserAgent = "PlayPair/0.4 (local development; +https://github.com/Jason-skd/play-pair-rev)"

type Photon struct {
	endpoint  string
	client    httpDoer
	mu        sync.Mutex
	failures  int
	downUntil time.Time
}

func NewPhoton(client *http.Client) *Photon {
	if client == nil {
		client = &http.Client{}
	}
	cloned := *client
	cloned.Timeout = 10 * time.Second
	cloned.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if transport := tunedTransport(); transport != nil {
		cloned.Transport = transport
	}
	return &Photon{endpoint: photonEndpoint, client: boundedHTTP{client: &cloned}}
}

type photonResponse struct {
	Features []struct {
		Properties struct {
			Name        string `json:"name"`
			Street      string `json:"street"`
			City        string `json:"city"`
			State       string `json:"state"`
			Country     string `json:"country"`
			CountryCode string `json:"countrycode"`
			OSMType     string `json:"osm_type"`
			OSMID       int64  `json:"osm_id"`
		} `json:"properties"`
		Geometry struct {
			Coordinates []float64 `json:"coordinates"`
		} `json:"geometry"`
	} `json:"features"`
}

func (p *Photon) Search(ctx context.Context, query, city, country string, limit int) ([]places.Place, error) {
	if p.down() {
		return nil, fault.Unavailable
	}
	parts := []string{query}
	if city != "" && !strings.Contains(query, city) {
		parts = append(parts, city)
	}
	if country != "" {
		parts = append(parts, country)
	}
	// Photon only supports default, de, en and fr; requesting zh returns HTTP 400.
	params := url.Values{"q": {strings.Join(parts, " ")}, "limit": {fmt.Sprint(limit)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fault.Invalid
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", photonUserAgent)
	resp, err := p.client.Do(req)
	if err != nil {
		p.fail()
		return nil, fmt.Errorf("photon request: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fault.RateLimited
	}
	if resp.StatusCode >= 500 {
		p.fail()
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fault.Unavailable
	}
	var result photonResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		p.fail()
		return nil, fault.Unavailable
	}
	p.succeed()
	country = strings.ToUpper(strings.TrimSpace(country))
	output := make([]places.Place, 0, len(result.Features))
	for _, feature := range result.Features {
		props := feature.Properties
		if len(feature.Geometry.Coordinates) < 2 {
			continue
		}
		if country != "" && strings.ToUpper(props.CountryCode) != country {
			continue
		}
		coordinate := geo.Coordinate{Longitude: feature.Geometry.Coordinates[0], Latitude: feature.Geometry.Coordinates[1]}
		if !coordinate.ValidGlobal() {
			continue
		}
		name := strings.TrimSpace(props.Name)
		if name == "" {
			name = strings.TrimSpace(props.Street)
		}
		if name == "" {
			name = strings.TrimSpace(props.City)
		}
		if name == "" {
			continue
		}
		address := strings.TrimSpace(strings.Join(nonEmpty(props.Street, props.City, props.State, props.Country), " · "))
		// Photon can return a country- or city-sized area for an unknown POI.
		// Keep only hits whose name/address actually echoes the query.
		if !photonRelevant(query, name+" "+address) {
			continue
		}
		output = append(output, places.Place{
			ID: fmt.Sprintf("osm:%s:%d", props.OSMType, props.OSMID), Name: name, Address: address,
			Coordinate: coordinate, CountryCode: strings.ToUpper(props.CountryCode), Source: "photon",
		})
	}
	return output, nil
}

// down is a short circuit for a provider that is blocked at the network
// level. Without it, every name variant waits for its own timeout before the
// fallback source gets a turn.
func (p *Photon) down() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.downUntil)
}

func (p *Photon) fail() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failures++
	if p.failures >= 2 {
		p.downUntil = time.Now().Add(2 * time.Minute)
	}
}

func (p *Photon) succeed() {
	p.mu.Lock()
	p.failures = 0
	p.downUntil = time.Time{}
	p.mu.Unlock()
}

func photonRelevant(query, haystack string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	haystack = strings.ToLower(haystack)
	if query == "" {
		return true
	}
	tokens := make([]string, 0, 8)
	fields := strings.FieldsFunc(query, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	})
	for _, field := range fields {
		if len([]rune(field)) >= 3 {
			tokens = append(tokens, field)
		}
	}
	runes := []rune(query)
	for start := 0; start+1 < len(runes); start++ {
		pair := string(runes[start : start+2])
		if unicode.Is(unicode.Han, runes[start]) && unicode.Is(unicode.Han, runes[start+1]) {
			tokens = append(tokens, pair)
		}
	}
	if len(tokens) == 0 {
		return true
	}
	for _, token := range tokens {
		if strings.Contains(haystack, token) {
			return true
		}
	}
	return false
}

func nonEmpty(values ...string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
