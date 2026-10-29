package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
)

type Amap struct {
	key      string
	endpoint string
	client   httpDoer
}

func NewAmap(key string, client *http.Client) *Amap {
	bounded := *client
	bounded.Timeout = 5 * time.Second
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Amap{key: key, endpoint: "https://restapi.amap.com", client: boundedHTTP{&bounded}}
}

func (provider *Amap) request(ctx context.Context, path string, params url.Values, target any) error {
	if provider.key == "" {
		return fault.Unavailable
	}
	params.Set("key", provider.key)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.endpoint+path+"?"+params.Encode(), nil)
	if err != nil {
		return fault.Unavailable
	}
	response, err := provider.client.Do(request)
	if err != nil {
		return fault.Unavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return fault.RateLimited
	}
	if response.StatusCode != http.StatusOK {
		return fault.Unavailable
	}
	var body json.RawMessage
	var envelope struct {
		Status   string `json:"status"`
		InfoCode string `json:"infocode"`
	}
	if json.NewDecoder(response.Body).Decode(&body) != nil || json.Unmarshal(body, &envelope) != nil {
		return fault.Unavailable
	}
	if envelope.Status != "1" {
		if envelope.InfoCode == "10003" || envelope.InfoCode == "10004" || envelope.InfoCode == "10044" {
			return fault.QuotaExceeded
		}
		return fault.Unavailable
	}
	if json.Unmarshal(body, target) != nil {
		return fault.Unavailable
	}
	return nil
}

func coordinates(raw string) (geo.Coordinate, error) {
	values := strings.Split(raw, ",")
	if len(values) != 2 {
		return geo.Coordinate{}, fault.Unavailable
	}
	longitude, first := strconv.ParseFloat(values[0], 64)
	latitude, second := strconv.ParseFloat(values[1], 64)
	point := geo.Coordinate{Longitude: longitude, Latitude: latitude}
	if first != nil || second != nil || !point.Valid() {
		return geo.Coordinate{}, fault.Unavailable
	}
	return point, nil
}

func (provider *Amap) Search(ctx context.Context, query, city string) ([]geo.Place, error) {
	params := url.Values{"keywords": {query}, "city": {city}, "citylimit": {"true"}, "offset": {"10"}, "page": {"1"}, "extensions": {"base"}}
	var result struct {
		Places []struct {
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Address  json.RawMessage `json:"address"`
			Location string          `json:"location"`
		} `json:"pois"`
	}
	if err := provider.request(ctx, "/v3/place/text", params, &result); err != nil {
		return nil, err
	}
	places := make([]geo.Place, 0, len(result.Places))
	for _, candidate := range result.Places {
		point, err := coordinates(candidate.Location)
		if err != nil || candidate.ID == "" || candidate.Name == "" {
			continue
		}
		var address string
		_ = json.Unmarshal(candidate.Address, &address)
		places = append(places, geo.Place{ID: candidate.ID, Name: candidate.Name, Address: address, Coordinate: point, Source: "amap"})
	}
	return places, nil
}

func (provider *Amap) Place(ctx context.Context, id string) (geo.Place, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return geo.Place{}, fault.Invalid
	}
	params := url.Values{"id": {id}, "extensions": {"base"}}
	var result struct {
		Places []struct {
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Address  json.RawMessage `json:"address"`
			Location string          `json:"location"`
		} `json:"pois"`
	}
	if err := provider.request(ctx, "/v3/place/detail", params, &result); err != nil {
		return geo.Place{}, err
	}
	if len(result.Places) == 0 {
		return geo.Place{}, fault.NotFound
	}
	candidate := result.Places[0]
	point, err := coordinates(candidate.Location)
	if err != nil || candidate.ID != id || candidate.Name == "" {
		return geo.Place{}, fault.Unavailable
	}
	var address string
	_ = json.Unmarshal(candidate.Address, &address)
	return geo.Place{
		ID: candidate.ID, Name: candidate.Name, Address: address, Coordinate: point, Source: "amap",
	}, nil
}

func location(point geo.Coordinate) string {
	return strconv.FormatFloat(point.Longitude, 'f', 6, 64) + "," + strconv.FormatFloat(point.Latitude, 'f', 6, 64)
}

func (provider *Amap) Walk(ctx context.Context, origin, destination geo.Coordinate) (geo.Route, error) {
	params := url.Values{"origin": {location(origin)}, "destination": {location(destination)}}
	var result struct {
		Route struct {
			Paths []struct {
				Distance string `json:"distance"`
				Duration string `json:"duration"`
			} `json:"paths"`
		} `json:"route"`
	}
	if err := provider.request(ctx, "/v3/direction/walking", params, &result); err != nil {
		return geo.Route{}, err
	}
	if len(result.Route.Paths) == 0 {
		return geo.Route{}, fault.NotFound
	}
	distance, first := strconv.Atoi(result.Route.Paths[0].Distance)
	duration, second := strconv.Atoi(result.Route.Paths[0].Duration)
	if first != nil || second != nil || distance <= 0 || duration <= 0 {
		return geo.Route{}, fault.Unavailable
	}
	return geo.Route{Origin: origin, Destination: destination, Mode: "walking", DistanceMeters: distance, DurationSeconds: duration, Source: "amap"}, nil
}
