package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/weather"
)

const (
	openMeteoGeoEndpoint = "https://geocoding-api.open-meteo.com/v1/search"
	metNorwayEndpoint    = "https://api.met.no/weatherapi/locationforecast/2.0/compact"
	weatherUserAgent     = "PlayPair/0.4 (local development; +https://github.com/Jason-skd/play-pair-rev)"
)

type METNorway struct {
	geoEndpoint         string
	forecastEndpoint    string
	probabilityEndpoint string
	archiveEndpoint     string
	client              httpDoer
}

func NewMETNorway(client *http.Client) *METNorway {
	if client == nil {
		client = &http.Client{}
	}
	cloned := *client
	cloned.Timeout = 12 * time.Second
	cloned.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &METNorway{
		geoEndpoint: openMeteoGeoEndpoint, forecastEndpoint: metNorwayEndpoint,
		probabilityEndpoint: "https://wttr.in", archiveEndpoint: "https://archive-api.open-meteo.com/v1/archive",
		client: boundedHTTP{client: &cloned},
	}
}

type openMeteoGeoResponse struct {
	Results []struct {
		Name      string  `json:"name"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Timezone  string  `json:"timezone"`
	} `json:"results"`
}

type metNorwayResponse struct {
	Properties struct {
		Timeseries []struct {
			Time time.Time `json:"time"`
			Data struct {
				Instant struct {
					Details struct {
						AirTemperature float64 `json:"air_temperature"`
					} `json:"details"`
				} `json:"instant"`
				Next1 *metPeriod `json:"next_1_hours"`
				Next6 *metPeriod `json:"next_6_hours"`
			} `json:"data"`
		} `json:"timeseries"`
	} `json:"properties"`
}

type metPeriod struct {
	Summary struct {
		SymbolCode string `json:"symbol_code"`
	} `json:"summary"`
	Details struct {
		PrecipitationAmount float64 `json:"precipitation_amount"`
	} `json:"details"`
}

type dayAggregate struct {
	date    string
	max     float64
	min     float64
	hasTemp bool
	precip  float64
	symbols map[string]int
}

func (p *METNorway) Forecast(ctx context.Context, query string, days int) (weather.Forecast, error) {
	if strings.TrimSpace(query) == "" {
		return weather.Forecast{}, fault.Invalid
	}
	geo, err := p.geocode(ctx, query)
	if err != nil {
		return weather.Forecast{}, err
	}
	loc, err := time.LoadLocation(geo.timezone)
	if err != nil {
		loc = time.UTC
	}
	params := url.Values{"lat": {fmt.Sprintf("%.4f", geo.latitude)}, "lon": {fmt.Sprintf("%.4f", geo.longitude)}}
	var result metNorwayResponse
	if err := p.get(ctx, p.forecastEndpoint, params, &result); err != nil {
		return weather.Forecast{}, err
	}
	if len(result.Properties.Timeseries) == 0 {
		return weather.Forecast{}, fault.NotFound
	}
	aggregates := map[string]*dayAggregate{}
	for _, item := range result.Properties.Timeseries {
		date := item.Time.In(loc).Format(time.DateOnly)
		aggregate := aggregates[date]
		if aggregate == nil {
			aggregate = &dayAggregate{date: date, symbols: map[string]int{}}
			aggregates[date] = aggregate
		}
		temperature := item.Data.Instant.Details.AirTemperature
		if !aggregate.hasTemp || temperature > aggregate.max {
			aggregate.max = temperature
		}
		if !aggregate.hasTemp || temperature < aggregate.min {
			aggregate.min = temperature
		}
		aggregate.hasTemp = true
		period := item.Data.Next6
		if period == nil {
			period = item.Data.Next1
		}
		if period != nil {
			aggregate.precip += period.Details.PrecipitationAmount
			if period.Summary.SymbolCode != "" {
				aggregate.symbols[period.Summary.SymbolCode]++
			}
		}
	}
	keys := make([]string, 0, len(aggregates))
	for key := range aggregates {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	probabilities := p.probabilities(ctx, geo.latitude, geo.longitude, geo.name)
	forecast := weather.Forecast{Location: geo.name}
	for _, key := range keys {
		aggregate := aggregates[key]
		probability, known := probabilities[aggregate.date]
		forecast.Days = append(forecast.Days, weather.Day{
			Date: aggregate.date, TextDay: metSymbolText(dominantSymbol(aggregate.symbols)),
			TextNight: metSymbolText(dominantSymbol(aggregate.symbols)),
			TempMax:   int(math.Round(aggregate.max)), TempMin: int(math.Round(aggregate.min)), Icon: dominantSymbol(aggregate.symbols),
			Precip: aggregate.precip, Probability: probability, ProbabilityKnown: known,
		})
		if len(forecast.Days) == days {
			break
		}
	}
	if len(forecast.Days) == 0 {
		return weather.Forecast{}, fault.NotFound
	}
	return forecast, nil
}

func (p *METNorway) History(ctx context.Context, query, start, end string) (weather.Forecast, error) {
	geo, err := p.geocode(ctx, query)
	if err != nil {
		return weather.Forecast{}, err
	}
	shiftedStart, err := shiftYear(start, -1)
	if err != nil {
		return weather.Forecast{}, fault.Invalid
	}
	shiftedEnd, err := shiftYear(end, -1)
	if err != nil {
		return weather.Forecast{}, fault.Invalid
	}
	params := url.Values{
		"latitude": {fmt.Sprintf("%.4f", geo.latitude)}, "longitude": {fmt.Sprintf("%.4f", geo.longitude)},
		"start_date": {shiftedStart}, "end_date": {shiftedEnd},
		"daily": {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum"}, "timezone": {"auto"},
	}
	var result struct {
		Daily struct {
			Time        []string  `json:"time"`
			WeatherCode []int     `json:"weather_code"`
			TempMax     []float64 `json:"temperature_2m_max"`
			TempMin     []float64 `json:"temperature_2m_min"`
			Precip      []float64 `json:"precipitation_sum"`
		} `json:"daily"`
	}
	if err := p.get(ctx, p.archiveEndpoint, params, &result); err != nil {
		return weather.Forecast{}, err
	}
	originalStart, _ := time.Parse(time.DateOnly, start)
	forecast := weather.Forecast{Location: geo.name, Reference: true}
	for index := range result.Daily.Time {
		if index >= len(result.Daily.TempMax) || index >= len(result.Daily.TempMin) {
			break
		}
		code := 0
		if index < len(result.Daily.WeatherCode) {
			code = result.Daily.WeatherCode[index]
		}
		precip := 0.0
		if index < len(result.Daily.Precip) {
			precip = result.Daily.Precip[index]
		}
		forecast.Days = append(forecast.Days, weather.Day{
			Date:    originalStart.AddDate(0, 0, index).Format(time.DateOnly),
			TextDay: wmoText(code), TextNight: wmoText(code),
			TempMax: int(math.Round(result.Daily.TempMax[index])), TempMin: int(math.Round(result.Daily.TempMin[index])),
			Precip: precip,
		})
	}
	if len(forecast.Days) == 0 {
		return weather.Forecast{}, fault.NotFound
	}
	return forecast, nil
}

func shiftYear(value string, years int) (string, error) {
	parsed, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return "", err
	}
	return parsed.AddDate(years, 0, 0).Format(time.DateOnly), nil
}

func wmoText(code int) string {
	switch {
	case code == 0:
		return "晴"
	case code <= 3:
		return "多云"
	case code == 45 || code == 48:
		return "雾"
	case code >= 51 && code <= 57:
		return "毛毛雨"
	case code >= 61 && code <= 67:
		return "雨"
	case code >= 71 && code <= 77:
		return "雪"
	case code >= 80 && code <= 82:
		return "阵雨"
	case code >= 85 && code <= 86:
		return "阵雪"
	case code >= 95:
		return "雷雨"
	default:
		return "天气参考"
	}
}

type geoPoint struct {
	name      string
	latitude  float64
	longitude float64
	timezone  string
}

var placeAliases = map[string]string{
	"东京": "Tokyo", "東京": "Tokyo", "大阪": "Osaka", "京都": "Kyoto", "北海道": "Hokkaido",
	"广州": "Guangzhou", "上海": "Shanghai", "北京": "Beijing", "成都": "Chengdu",
	"佛山": "Foshan", "顺德": "Foshan", "深圳": "Shenzhen", "杭州": "Hangzhou", "苏州": "Suzhou",
}

func (p *METNorway) geocode(ctx context.Context, query string) (geoPoint, error) {
	var lastErr error
	for _, candidate := range geocodeCandidates(query) {
		point, err := p.lookupPlace(ctx, candidate)
		if err == nil {
			return point, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fault.NotFound
	}
	return geoPoint{}, lastErr
}

func geocodeCandidates(query string) []string {
	query = strings.TrimSpace(query)
	candidates := []string{query}
	if alias, ok := placeAliases[query]; ok {
		candidates = []string{alias, query}
	}
	if index := strings.IndexAny(query, "（("); index > 0 {
		candidates = append(candidates, strings.TrimSpace(query[:index]))
	}
	for _, candidate := range append([]string(nil), candidates...) {
		if alias, ok := placeAliases[candidate]; ok {
			candidates = append(candidates, alias)
		}
		for key, alias := range placeAliases {
			if strings.HasPrefix(candidate, key) {
				candidates = append(candidates, alias)
				break
			}
		}
	}
	seen := map[string]bool{}
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		result = append(result, candidate)
		if len(result) == 5 {
			break
		}
	}
	return result
}

func (p *METNorway) lookupPlace(ctx context.Context, query string) (geoPoint, error) {
	params := url.Values{"name": {query}, "count": {"1"}, "language": {"zh"}, "format": {"json"}}
	var result openMeteoGeoResponse
	if err := p.get(ctx, p.geoEndpoint, params, &result); err != nil {
		return geoPoint{}, err
	}
	if len(result.Results) == 0 {
		return geoPoint{}, fault.NotFound
	}
	item := result.Results[0]
	return geoPoint{name: item.Name, latitude: item.Latitude, longitude: item.Longitude, timezone: item.Timezone}, nil
}

func (p *METNorway) probabilities(ctx context.Context, latitude, longitude float64, name string) map[string]int {
	if p.probabilityEndpoint == "" {
		return map[string]int{}
	}
	for _, location := range []string{
		strconv.FormatFloat(latitude, 'f', 4, 64) + "," + strconv.FormatFloat(longitude, 'f', 4, 64),
		url.PathEscape(name),
	} {
		if result := p.fetchProbabilities(ctx, location); len(result) > 0 {
			return result
		}
	}
	return map[string]int{}
}

func (p *METNorway) fetchProbabilities(ctx context.Context, location string) map[string]int {
	result := map[string]int{}
	var response struct {
		Weather []struct {
			Date   string `json:"date"`
			Hourly []struct {
				ChanceOfRain string `json:"chanceofrain"`
			} `json:"hourly"`
		} `json:"weather"`
	}
	if err := p.get(ctx, p.probabilityEndpoint+"/"+location, url.Values{"format": {"j1"}}, &response); err != nil {
		return result
	}
	for _, day := range response.Weather {
		for _, hour := range day.Hourly {
			value, err := strconv.Atoi(hour.ChanceOfRain)
			if err == nil && value > result[day.Date] {
				result[day.Date] = value
			}
		}
	}
	return result
}

func (p *METNorway) get(ctx context.Context, endpoint string, params url.Values, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return fault.Invalid
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", weatherUserAgent)
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("weather request: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return fault.Unavailable
	}
	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		return fault.Unavailable
	}
	return nil
}

func dominantSymbol(symbols map[string]int) string {
	best, count := "", 0
	for symbol, value := range symbols {
		if value > count {
			best, count = symbol, value
		}
	}
	return best
}

func metSymbolText(code string) string {
	switch {
	case strings.Contains(code, "thunder"):
		return "雷雨"
	case strings.Contains(code, "snow"), strings.Contains(code, "sleet"):
		return "雪"
	case strings.Contains(code, "heavyrain"):
		return "大雨"
	case strings.Contains(code, "rain"), strings.Contains(code, "showers"):
		return "雨"
	case strings.Contains(code, "fog"):
		return "雾"
	case strings.Contains(code, "partlycloudy"):
		return "多云"
	case strings.Contains(code, "cloudy"):
		return "阴"
	case strings.Contains(code, "fair"):
		return "晴间多云"
	case strings.Contains(code, "clear"):
		return "晴"
	default:
		return code
	}
}
