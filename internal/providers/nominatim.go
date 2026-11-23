package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/places"
)

const nominatimEndpoint = "https://nominatim.openstreetmap.org/search"

// Nominatim fills the gap when Photon is unreachable or does not index a
// well-known venue. The public instance requires one request per second and a
// descriptive user agent; the shared cache in places.Service keeps repeat map
// opens off the network entirely.
type Nominatim struct {
	endpoint    string
	client      httpDoer
	userAgent   string
	minInterval time.Duration
	mu          sync.Mutex
	last        time.Time
}

func NewNominatim(client *http.Client) *Nominatim {
	if client == nil {
		client = &http.Client{}
	}
	cloned := *client
	cloned.Timeout = 8 * time.Second
	cloned.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if transport := tunedTransport(); transport != nil {
		cloned.Transport = transport
	}
	return &Nominatim{
		endpoint:    nominatimEndpoint,
		client:      boundedHTTP{client: &cloned},
		userAgent:   "PlayPair/0.4 (local development; +https://github.com/Jason-skd/play-pair-rev)",
		minInterval: time.Second,
	}
}

type nominatimResult struct {
	PlaceID     int64             `json:"place_id"`
	Lat         string            `json:"lat"`
	Lon         string            `json:"lon"`
	DisplayName string            `json:"display_name"`
	Type        string            `json:"type"`
	Class       string            `json:"class"`
	OSMType     string            `json:"osm_type"`
	OSMID       int64             `json:"osm_id"`
	Address     map[string]string `json:"address"`
	Namedetails map[string]string `json:"namedetails"`
}

func (p *Nominatim) Search(ctx context.Context, query, city, country string, limit int) ([]places.Place, error) {
	query, city = strings.TrimSpace(query), strings.TrimSpace(city)
	if query == "" {
		return nil, fault.Invalid
	}
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	parts := []string{query}
	if city != "" && !strings.Contains(query, city) {
		parts = append(parts, city)
	}
	count := limit * 2
	if count < 3 {
		count = 3
	}
	if count > 10 {
		count = 10
	}
	params := url.Values{
		"q":               {strings.Join(parts, " ")},
		"format":          {"jsonv2"},
		"addressdetails":  {"1"},
		"namedetails":     {"1"},
		"limit":           {fmt.Sprint(count)},
		"accept-language": {"zh-CN,zh,en"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fault.Invalid
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", p.userAgent)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nominatim request: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fault.Unavailable
	}
	var result []nominatimResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fault.Unavailable
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	output := make([]places.Place, 0, len(result))
	for _, item := range result {
		point, ok := nominatimCoordinate(item.Lat, item.Lon)
		if !ok {
			continue
		}
		code := strings.ToUpper(item.Address["country_code"])
		if country != "" && code != country {
			continue
		}
		name := nominatimName(item, query)
		if name == "" {
			continue
		}
		haystack := name + " " + item.DisplayName
		for _, value := range item.Namedetails {
			haystack += " " + value
		}
		if !photonRelevant(query, haystack) {
			continue
		}
		output = append(output, places.Place{
			ID: fmt.Sprintf("osm:%s:%d", item.OSMType, item.OSMID), Name: name,
			Address: nominatimAddress(item), Coordinate: point, CountryCode: code, Source: "nominatim",
		})
		if len(output) == limit {
			break
		}
	}
	return output, nil
}

func (p *Nominatim) wait(ctx context.Context) error {
	p.mu.Lock()
	delay := p.minInterval - time.Since(p.last)
	if delay <= 0 {
		p.last = time.Now()
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return fault.Unavailable
	}
	p.mu.Lock()
	p.last = time.Now()
	p.mu.Unlock()
	return nil
}

func nominatimCoordinate(lat, lon string) (geo.Coordinate, bool) {
	latitude, first := strconv.ParseFloat(strings.TrimSpace(lat), 64)
	longitude, second := strconv.ParseFloat(strings.TrimSpace(lon), 64)
	point := geo.Coordinate{Latitude: latitude, Longitude: longitude}
	return point, first == nil && second == nil && point.ValidGlobal()
}

func nominatimName(item nominatimResult, query string) string {
	queryHasHan := false
	for _, char := range query {
		if unicode.Is(unicode.Han, char) {
			queryHasHan = true
			break
		}
	}
	if queryHasHan {
		for _, key := range []string{"name:zh", "name:zh-Hans", "name:zh-CN", "name:zh-Hant", "official_name:zh", "name"} {
			value := strings.TrimSpace(item.Namedetails[key])
			if value != "" && strings.Contains(value, strings.TrimSpace(query)) {
				return strings.TrimSpace(query)
			}
		}
	}
	if value := strings.TrimSpace(item.Namedetails["name"]); value != "" {
		return value
	}
	first := strings.TrimSpace(strings.SplitN(item.DisplayName, ",", 2)[0])
	if first != "" {
		return first
	}
	for _, key := range []string{"name", "house_name", "road", "suburb", "city", "town", "village", "county"} {
		if value := strings.TrimSpace(item.Address[key]); value != "" {
			return value
		}
	}
	return ""
}

func nominatimAddress(item nominatimResult) string {
	parts := make([]string, 0, 6)
	seen := map[string]bool{}
	for _, key := range []string{"house_number", "road", "suburb", "city", "town", "village", "municipality", "county", "state", "country"} {
		value := strings.TrimSpace(item.Address[key])
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		parts = append(parts, value)
	}
	if len(parts) == 0 {
		return strings.TrimSpace(item.DisplayName)
	}
	return strings.Join(parts, " · ")
}
