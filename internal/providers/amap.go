package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
)

const maxStaticMapBytes = 4 << 20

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
	if err := amapEnvelopeError(envelope.Status, envelope.InfoCode); err != nil {
		return err
	}
	if json.Unmarshal(body, target) != nil {
		return fault.Unavailable
	}
	return nil
}

func amapEnvelopeError(status, infoCode string) error {
	if status == "1" {
		return nil
	}
	if infoCode == "10003" || infoCode == "10004" || infoCode == "10044" {
		return fault.QuotaExceeded
	}
	return fault.Unavailable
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
	return geo.GCJ02ToWGS84(point), nil
}

func (provider *Amap) Search(ctx context.Context, query, city string) ([]geo.Place, error) {
	params := url.Values{"keywords": {query}, "city": {city}, "citylimit": {"true"}, "offset": {"10"}, "page": {"1"}, "extensions": {"base"}}
	var result struct {
		Places []struct {
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Address  json.RawMessage `json:"address"`
			Location string          `json:"location"`
			Pname    string          `json:"pname"`
			CityName string          `json:"cityname"`
			AdName   string          `json:"adname"`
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
		places = append(places, geo.Place{
			ID: candidate.ID, Name: candidate.Name,
			Address:    amapAddress(candidate.Address, candidate.Pname, candidate.CityName, candidate.AdName),
			Coordinate: point, Source: "amap",
		})
	}
	return places, nil
}

// amapAddress keeps the street address when present and always appends the
// administrative hierarchy so callers can reject a same-name POI in another
// province instead of trusting the first keyword hit.
func amapAddress(raw json.RawMessage, pname, cityname, adname string) string {
	var street string
	_ = json.Unmarshal(raw, &street)
	parts := []string{strings.TrimSpace(street)}
	for _, value := range []string{strings.TrimSpace(adname), strings.TrimSpace(cityname), strings.TrimSpace(pname)} {
		if value == "" || value == "[]" {
			continue
		}
		duplicate := false
		for _, existing := range parts {
			if existing == value {
				duplicate = true
				break
			}
		}
		if !duplicate {
			parts = append(parts, value)
		}
	}
	return strings.Join(nonEmpty(parts...), " · ")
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
			Pname    string          `json:"pname"`
			CityName string          `json:"cityname"`
			AdName   string          `json:"adname"`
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
	return geo.Place{
		ID: candidate.ID, Name: candidate.Name,
		Address:    amapAddress(candidate.Address, candidate.Pname, candidate.CityName, candidate.AdName),
		Coordinate: point, Source: "amap",
	}, nil
}

func location(point geo.Coordinate) string {
	return strconv.FormatFloat(point.Longitude, 'f', 6, 64) + "," + strconv.FormatFloat(point.Latitude, 'f', 6, 64)
}

func (provider *Amap) Walk(ctx context.Context, origin, destination geo.Coordinate) (geo.Route, error) {
	params := url.Values{
		"origin":      {location(geo.WGS84ToGCJ02(origin))},
		"destination": {location(geo.WGS84ToGCJ02(destination))},
	}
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

func staticMapMarkers(markers []geo.MapMarker) string {
	styles := make([]string, 0, len(markers))
	for _, marker := range markers {
		styles = append(styles, "mid,,"+marker.Label+":"+location(geo.WGS84ToGCJ02(marker.Coordinate)))
	}
	return strings.Join(styles, "|")
}

func (provider *Amap) StaticMap(ctx context.Context, request geo.MapRequest) (geo.MapImage, error) {
	if provider.key == "" {
		return geo.MapImage{}, fault.Unavailable
	}
	params := url.Values{
		"key":      {provider.key},
		"location": {location(geo.WGS84ToGCJ02(request.Center))},
		"zoom":     {strconv.Itoa(request.Zoom)},
		"size":     {strconv.Itoa(request.Width) + "*" + strconv.Itoa(request.Height)},
		"scale":    {"1"},
	}
	if len(request.Markers) > 0 {
		params.Set("markers", staticMapMarkers(request.Markers))
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.endpoint+"/v3/staticmap?"+params.Encode(), nil)
	if err != nil {
		return geo.MapImage{}, fault.Unavailable
	}
	response, err := provider.client.Do(httpRequest)
	if err != nil {
		return geo.MapImage{}, fault.Unavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return geo.MapImage{}, fault.RateLimited
	}
	if response.StatusCode != http.StatusOK {
		return geo.MapImage{}, fault.Unavailable
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxStaticMapBytes+1))
	if err != nil || len(body) == 0 || len(body) > maxStaticMapBytes {
		return geo.MapImage{}, fault.Unavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil {
		return geo.MapImage{}, fault.Unavailable
	}
	if mediaType == "application/json" {
		var envelope struct {
			Status   string `json:"status"`
			InfoCode string `json:"infocode"`
		}
		if json.Unmarshal(body, &envelope) != nil {
			return geo.MapImage{}, fault.Unavailable
		}
		if err := amapEnvelopeError(envelope.Status, envelope.InfoCode); err != nil {
			return geo.MapImage{}, err
		}
		return geo.MapImage{}, fault.Unavailable
	}
	if mediaType != "image/png" {
		return geo.MapImage{}, fault.Unavailable
	}
	config, err := png.DecodeConfig(bytes.NewReader(body))
	if err != nil || config.Width != request.Width || config.Height != request.Height {
		return geo.MapImage{}, fault.Unavailable
	}
	return geo.MapImage{Data: body}, nil
}
