package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/places"
)

const wikipediaAPI = "https://%s.wikipedia.org/w/api.php"
const wikidataAPI = "https://www.wikidata.org/w/api.php"

// WikipediaPlaces resolves well-known venues through their encyclopedia
// entries. It is the most reliable key-free source for named attractions in
// mainland China and overseas when OSM search services are unreachable.
type WikipediaPlaces struct {
	client httpDoer
	wiki   string
	wd     string
}

func NewWikipediaPlaces(client *http.Client) *WikipediaPlaces {
	if client == nil {
		client = &http.Client{}
	}
	cloned := *client
	cloned.Timeout = 10 * time.Second
	cloned.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if transport := tunedTransport(); transport != nil {
		cloned.Transport = transport
	}
	return &WikipediaPlaces{client: boundedHTTP{client: &cloned}, wiki: wikipediaAPI, wd: wikidataAPI}
}

type wikipediaPlacesResponse struct {
	Query struct {
		Pages map[string]struct {
			PageID      int64  `json:"pageid"`
			Title       string `json:"title"`
			Coordinates []struct {
				Lat float64 `json:"lat"`
				Lon float64 `json:"lon"`
			} `json:"coordinates"`
			PageProps struct {
				WikibaseItem string `json:"wikibase_item"`
			} `json:"pageprops"`
		} `json:"pages"`
	} `json:"query"`
}

func (p *WikipediaPlaces) Search(ctx context.Context, query, city, country string, limit int) ([]places.Place, error) {
	query, city = strings.TrimSpace(query), strings.TrimSpace(city)
	if query == "" || limit < 1 {
		return nil, fault.Invalid
	}
	language := "en"
	if hasHan(query) {
		language = "zh"
		if strings.EqualFold(country, "JP") && hasKana(query) {
			language = "ja"
		}
	}
	search := query
	cityHint := wikipediaCityHint(city)
	if cityHint != "" && !strings.Contains(query, cityHint) {
		search += " " + cityHint
	}
	count := limit * 2
	if count < 3 {
		count = 3
	}
	if count > 10 {
		count = 10
	}
	endpoint := fmt.Sprintf(p.wiki, language)
	params := url.Values{
		"action": {"query"}, "generator": {"search"}, "gsrsearch": {search},
		"gsrlimit": {fmt.Sprint(count)}, "prop": {"coordinates|pageprops"},
		"format": {"json"}, "redirects": {"1"},
	}
	var result wikipediaPlacesResponse
	if err := p.get(ctx, endpoint, params, &result); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
			return nil, err
		}
		if retryErr := p.get(ctx, endpoint, params, &result); retryErr != nil {
			return nil, retryErr
		}
	}
	type page struct {
		id    int64
		title string
		lat   float64
		lon   float64
		ok    bool
		qid   string
	}
	pages := make([]page, 0, len(result.Query.Pages))
	for _, item := range result.Query.Pages {
		entry := page{id: item.PageID, title: item.Title, qid: item.PageProps.WikibaseItem}
		if len(item.Coordinates) > 0 {
			entry.lat, entry.lon, entry.ok = item.Coordinates[0].Lat, item.Coordinates[0].Lon, true
		}
		pages = append(pages, entry)
	}
	// Pages without coordinates often still have a Wikidata P625 claim.
	qids := make([]string, 0, len(pages))
	for _, item := range pages {
		if !item.ok && item.qid != "" && len(qids) < 3 {
			qids = append(qids, item.qid)
		}
	}
	coordinates := map[string]geo.Coordinate{}
	if len(qids) > 0 {
		coordinates = p.wikidataCoordinates(ctx, qids)
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	output := make([]places.Place, 0, len(pages))
	for _, item := range pages {
		point := geo.Coordinate{Latitude: item.lat, Longitude: item.lon}
		if !item.ok {
			var found bool
			point, found = coordinates[item.qid]
			if !found {
				continue
			}
		}
		if !point.ValidGlobal() {
			continue
		}
		name := wikipediaName(query, item.title)
		if name == "" || !photonRelevant(query, name+" "+item.title) {
			continue
		}
		output = append(output, places.Place{
			ID: fmt.Sprintf("wikipedia:%s:%d", language, item.id), Name: name,
			Address: city, Coordinate: point, CountryCode: country, Source: "wikipedia",
		})
		if len(output) == limit {
			break
		}
	}
	return output, nil
}

func (p *WikipediaPlaces) wikidataCoordinates(ctx context.Context, qids []string) map[string]geo.Coordinate {
	params := url.Values{
		"action": {"wbgetentities"}, "ids": {strings.Join(qids, "|")},
		"props": {"claims"}, "format": {"json"},
	}
	var result struct {
		Entities map[string]struct {
			Claims map[string][]struct {
				Mainsnak struct {
					Datavalue struct {
						Value struct {
							Latitude  float64 `json:"latitude"`
							Longitude float64 `json:"longitude"`
						} `json:"value"`
					} `json:"datavalue"`
				} `json:"mainsnak"`
			} `json:"claims"`
		} `json:"entities"`
	}
	if err := p.get(ctx, p.wd, params, &result); err != nil {
		return nil
	}
	output := map[string]geo.Coordinate{}
	for qid, entity := range result.Entities {
		claims := entity.Claims["P625"]
		if len(claims) == 0 {
			continue
		}
		value := claims[0].Mainsnak.Datavalue.Value
		point := geo.Coordinate{Latitude: value.Latitude, Longitude: value.Longitude}
		if point.ValidGlobal() {
			output[qid] = point
		}
	}
	return output
}

func (p *WikipediaPlaces) get(ctx context.Context, endpoint string, params url.Values, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return fault.Invalid
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", photonUserAgent)
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("wikipedia request: %w: %w", fault.Unavailable, ctx.Err())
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

// wikipediaName keeps the itinerary's spelling when the article title differs
// only by traditional/simplified characters or a disambiguation suffix.
func wikipediaName(query, title string) string {
	title = strings.TrimSpace(title)
	if index := strings.IndexAny(title, "（("); index > 0 {
		title = strings.TrimSpace(title[:index])
	}
	if !hasHan(query) {
		return title
	}
	queryRunes, titleRunes := []rune(strings.TrimSpace(query)), []rune(title)
	if strings.Contains(title, query) {
		return strings.TrimSpace(query)
	}
	if strings.Contains(query, title) && len(queryRunes)-len(titleRunes) <= 1 {
		return strings.TrimSpace(query)
	}
	// Traditional/simplified variants share a two-character run but not the
	// whole string. A much shorter article title is a generic parent article
	// (e.g. 博物馆 for 大英博物馆) and is not the venue.
	if sharedHanBigram(query, title) && len(titleRunes) >= len(queryRunes)-1 {
		return strings.TrimSpace(query)
	}
	return ""
}

func wikipediaCityHint(city string) string {
	city = strings.TrimSpace(city)
	if !hasHan(city) {
		return city
	}
	runes := []rune(city)
	if len(runes) <= 4 {
		return city
	}
	// 佛山顺德大良 is a compound of several levels; the provider needs a
	// searchable city, not the whole itinerary label.
	return string(runes[:2])
}

func hasKana(value string) bool {
	for _, char := range value {
		if unicode.In(char, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

func sharedHanBigram(left, right string) bool {
	runes := []rune(left)
	for start := 0; start+1 < len(runes); start++ {
		if unicode.Is(unicode.Han, runes[start]) && unicode.Is(unicode.Han, runes[start+1]) &&
			strings.Contains(right, string(runes[start:start+2])) {
			return true
		}
	}
	return false
}
