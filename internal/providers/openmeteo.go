package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/places"
)

const openMeteoGeocodingEndpoint = "https://geocoding-api.open-meteo.com/v1/search"

// OpenMeteoGeocoder provides a key-free global gazetteer fallback. It covers
// populated places and administrative areas; it is not a POI database, so a
// missing result stays unresolved instead of being guessed.
type OpenMeteoGeocoder struct {
	endpoint string
	client   httpDoer
	sem      chan struct{}
}

func NewOpenMeteoGeocoder(client *http.Client) *OpenMeteoGeocoder {
	if client == nil {
		client = &http.Client{}
	}
	cloned := *client
	cloned.Timeout = 12 * time.Second
	return &OpenMeteoGeocoder{
		endpoint: openMeteoGeocodingEndpoint, client: boundedHTTP{client: &cloned},
		sem: make(chan struct{}, 4),
	}
}

type openMeteoResponse struct {
	Results []struct {
		ID          int64   `json:"id"`
		Name        string  `json:"name"`
		Latitude    float64 `json:"latitude"`
		Longitude   float64 `json:"longitude"`
		FeatureCode string  `json:"feature_code"`
		CountryCode string  `json:"country_code"`
		Country     string  `json:"country"`
		Admin1      string  `json:"admin1"`
		Admin2      string  `json:"admin2"`
		Admin3      string  `json:"admin3"`
		Admin4      string  `json:"admin4"`
		Population  int64   `json:"population"`
	} `json:"results"`
}

func (p *OpenMeteoGeocoder) Search(ctx context.Context, query, city, country string, limit int) ([]places.Place, error) {
	language := "en"
	if containsHan(query) {
		language = "zh"
	}
	return p.search(ctx, query, city, country, limit, language)
}

// Localize returns a provider's English name for a local-language query so
// image sources that index English tags can still cover unlisted destinations.
func (p *OpenMeteoGeocoder) Localize(ctx context.Context, query, city, country string) (string, error) {
	found, err := p.search(ctx, query, city, country, 3, "en")
	if err != nil || len(found) == 0 {
		return "", err
	}
	return found[0].Name, nil
}

func (p *OpenMeteoGeocoder) search(ctx context.Context, query, city, country string, limit int, language string) ([]places.Place, error) {
	query = strings.TrimSpace(query)
	if query == "" || limit < 1 {
		return nil, fault.Invalid
	}
	count := limit * 5
	if count < 10 {
		count = 10
	}
	if count > 50 {
		count = 50
	}
	params := url.Values{
		"name": {query}, "count": {fmt.Sprint(count)}, "language": {language}, "format": {"json"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fault.Invalid
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", photonUserAgent)
	if p.sem != nil {
		select {
		case p.sem <- struct{}{}:
			defer func() { <-p.sem }()
		case <-ctx.Done():
			return nil, fmt.Errorf("open-meteo geocoding request: %w", fault.Unavailable)
		}
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("open-meteo geocoding request: %w: %w", fault.Unavailable, ctx.Err())
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		resp.Body.Close()
		// The public endpoint can briefly throttle a map-sized burst.
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return nil, fmt.Errorf("open-meteo geocoding request: %w", fault.Unavailable)
		}
		retry := req.Clone(ctx)
		resp, err = p.client.Do(retry)
		if err != nil {
			return nil, fmt.Errorf("open-meteo geocoding request: %w: %w", fault.Unavailable, ctx.Err())
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fault.Unavailable
	}
	var result openMeteoResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fault.Unavailable
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	type scored struct {
		place places.Place
		score int
	}
	ranked := make([]scored, 0, len(result.Results))
	for _, candidate := range result.Results {
		code := strings.ToUpper(candidate.CountryCode)
		if country != "" && code != country {
			continue
		}
		coordinate := geo.Coordinate{Longitude: candidate.Longitude, Latitude: candidate.Latitude}
		if !coordinate.ValidGlobal() {
			continue
		}
		name := strings.TrimSpace(candidate.Name)
		if name == "" {
			continue
		}
		address := uniqueJoin(" · ", candidate.Admin2, candidate.Admin1, candidate.Country)
		contextScore := placeContextScore(city, candidate.Name, candidate.Admin1, candidate.Admin2, candidate.Admin3, candidate.Admin4)
		// With a city context, a same-name place in another province is a
		// mismatch, not a useful fallback. Leave it unresolved instead.
		if strings.TrimSpace(city) != "" && contextScore == 0 {
			continue
		}
		ranked = append(ranked, scored{
			place: places.Place{
				ID: fmt.Sprintf("open-meteo:%d", candidate.ID), Name: name, Address: address,
				Coordinate: coordinate, CountryCode: code, Source: "open-meteo",
			},
			score: contextScore + featureScore(candidate.FeatureCode),
		})
	}
	sort.SliceStable(ranked, func(left, right int) bool { return ranked[left].score > ranked[right].score })
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	output := make([]places.Place, 0, len(ranked))
	for _, item := range ranked {
		output = append(output, item.place)
	}
	return output, nil
}

// placeContextScore prefers a gazetteer hit in the trip's own administrative
// area. Bigrams let "佛山顺德大良" match admin fields such as 佛山市 / 顺德区
// without maintaining a city list.
func placeContextScore(city string, values ...string) int {
	city = strings.TrimSpace(city)
	if city == "" {
		return 0
	}
	cleanCity := strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			return char
		}
		return ' '
	}, city)
	haystack := strings.Join(values, " ")
	words := wordSet(haystack)
	score := 0
	for _, token := range contextTokens(cleanCity) {
		if contextTokenPresent(haystack, words, token) {
			switch len([]rune(token)) {
			case 2:
				score += 3
			case 3:
				score += 4
			default:
				score += 5
			}
		}
	}
	return score
}

// contextTokens yields administrative names suitable for matching a city hint.
// CJK names are matched as substrings and bigrams because they have no word
// boundaries; Latin names are matched as whole words only. Treating Latin
// bigrams as meaningful made "Noboribetsu" match "Nagano" through "no" and
// "Chenzhou" match "China" through "ch", pulling in wrong-region results.
func contextTokens(value string) []string {
	fields := strings.Fields(value)
	seen := map[string]bool{}
	tokens := make([]string, 0, len(fields)*3)
	add := func(token string) {
		token = strings.TrimSpace(token)
		if !hasHan(token) {
			token = strings.ToLower(token)
		}
		token = strings.TrimFunc(token, func(char rune) bool {
			return strings.ContainsRune("省市区县镇乡街道村", char)
		})
		runeCount := len([]rune(token))
		if runeCount < 2 || seen[token] {
			return
		}
		seen[token] = true
		tokens = append(tokens, token)
	}
	for _, field := range fields {
		add(field)
		runes := []rune(field)
		if hasHan(field) && len(runes) > 4 {
			for start := 0; start+2 <= len(runes); start++ {
				add(string(runes[start : start+2]))
			}
		}
	}
	return tokens
}

func hasHan(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}

func wordSet(value string) map[string]bool {
	words := map[string]bool{}
	for _, field := range strings.FieldsFunc(strings.ToLower(value), func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	}) {
		words[field] = true
	}
	return words
}

func contextTokenPresent(haystack string, words map[string]bool, token string) bool {
	if hasHan(token) {
		return strings.Contains(haystack, token)
	}
	return words[strings.ToLower(token)]
}

func featureScore(code string) int {
	switch {
	case strings.HasPrefix(code, "PPLA"):
		return 4
	case strings.HasPrefix(code, "PPL"):
		return 2
	case strings.HasPrefix(code, "ADM"):
		return 1
	default:
		return 0
	}
}

func containsHan(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}

func uniqueJoin(separator string, values ...string) string {
	seen := map[string]bool{}
	output := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		output = append(output, value)
	}
	return strings.Join(output, separator)
}
