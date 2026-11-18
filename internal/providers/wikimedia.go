package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/media"
)

const (
	wikidataEndpoint = "https://www.wikidata.org/w/api.php"
	commonsEndpoint  = "https://commons.wikimedia.org/w/api.php"
	mediaUserAgent   = "PlayPair/0.4 (local development; +https://github.com/Jason-skd/play-pair-rev)"
	maxImageBytes    = 4 << 20
)

var wikipediaEndpoints = map[string]string{
	"zh": "https://zh.wikipedia.org/w/api.php",
	"ja": "https://ja.wikipedia.org/w/api.php",
	"en": "https://en.wikipedia.org/w/api.php",
}

type Wikimedia struct {
	wikidata  string
	commons   string
	wikipedia map[string]string
	json      httpDoer
	raw       httpDoer
}

func NewWikimedia(client *http.Client) *Wikimedia {
	if client == nil {
		client = &http.Client{}
	}
	jsonClient := *client
	jsonClient.Timeout = 8 * time.Second
	jsonClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	rawClient := *client
	rawClient.Timeout = 10 * time.Second
	rawClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if transport := tunedTransport(); transport != nil {
		jsonClient.Transport = transport
		rawClient.Transport = transport
	}
	endpoints := make(map[string]string, len(wikipediaEndpoints))
	for lang, endpoint := range wikipediaEndpoints {
		endpoints[lang] = endpoint
	}
	return &Wikimedia{
		wikidata: wikidataEndpoint, commons: commonsEndpoint, wikipedia: endpoints,
		json: boundedHTTP{client: &jsonClient}, raw: &rawClient,
	}
}

func (p *Wikimedia) Search(ctx context.Context, query media.Query) ([]media.Image, error) {
	if query.Kind != media.KindPlace && query.Kind != media.KindDestination {
		return nil, nil
	}
	entity, ok, err := p.resolveEntity(ctx, query)
	if err != nil || !ok {
		return nil, err
	}
	image, ok, err := p.imageForEntity(ctx, query, entity)
	if err != nil || !ok {
		return nil, err
	}
	return []media.Image{image}, nil
}

type wdSearchResult struct {
	ID          string
	Label       string
	Description string
	MatchType   string
}

type wdSearchResponse struct {
	Search []struct {
		ID          string `json:"id"`
		Label       string `json:"label"`
		Description string `json:"description"`
		Match       struct {
			Type string `json:"type"`
		} `json:"match"`
	} `json:"search"`
}

type wdTerm struct {
	Language string `json:"language"`
	Value    string `json:"value"`
}

type wdSitelink struct {
	Title string `json:"title"`
}

type wdSnak struct {
	DataValue struct {
		Value json.RawMessage `json:"value"`
		Type  string          `json:"type"`
	} `json:"datavalue"`
}

type wdClaim struct {
	MainSnak wdSnak `json:"mainsnak"`
}

type wdEntity struct {
	ID           string                `json:"id"`
	Labels       map[string]wdTerm     `json:"labels"`
	Aliases      map[string][]wdTerm   `json:"aliases"`
	Descriptions map[string]wdTerm     `json:"descriptions"`
	Claims       map[string][]wdClaim  `json:"claims"`
	Sitelinks    map[string]wdSitelink `json:"sitelinks"`
}

type wdEntitiesResponse struct {
	Entities map[string]wdEntity `json:"entities"`
}

func (p *Wikimedia) resolveEntity(ctx context.Context, query media.Query) (wdEntity, bool, error) {
	names := searchNames(query)
	var candidates []wdSearchResult
	index := map[string]int{}
	for _, name := range names {
		results, err := p.searchEntities(ctx, name, query.City)
		if err != nil {
			return wdEntity{}, false, err
		}
		best := 0
		for _, result := range results {
			score := searchScore(result, names, query.City)
			// The same entity can come back under a label and an alias; keep the
			// better-matching variant instead of dropping it as a duplicate.
			if position, ok := index[result.ID]; ok {
				if score > searchScore(candidates[position], names, query.City) {
					candidates[position] = result
				}
			} else {
				index[result.ID] = len(candidates)
				candidates = append(candidates, result)
			}
			if score > best {
				best = score
			}
		}
		// An exact label/alias match is enough; do not keep querying alternate names.
		if best >= 100 {
			break
		}
	}
	if len(candidates) == 0 {
		return wdEntity{}, false, nil
	}
	sortSearchResults(candidates, names, query.City)
	if len(candidates) > 4 {
		candidates = candidates[:4]
	}
	ids := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.ID)
	}
	entities, err := p.fetchEntities(ctx, ids)
	if err != nil {
		return wdEntity{}, false, err
	}
	entity, ok := rankEntities(entities, names, query)
	if !ok {
		return wdEntity{}, false, nil
	}
	if query.Kind == media.KindPlace && !hasCoordinates(entity) && hasPlaceSuffix(query.Text) {
		if part, ok := p.placePart(ctx, entity, query.Text); ok {
			entity = part
		}
	}
	if query.Kind == media.KindPlace && !hasCoordinates(entity) {
		return wdEntity{}, false, nil
	}
	return entity, true, nil
}

func (p *Wikimedia) searchEntities(ctx context.Context, name, city string) ([]wdSearchResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	langs := []string{"en", "ja"}
	if hasCJK(name) {
		langs = []string{"zh", "ja"}
	}
	results := make([]wdSearchResult, 0, 10)
	for _, lang := range langs {
		var response wdSearchResponse
		err := p.getJSON(ctx, p.wikidata, url.Values{
			"action": {"wbsearchentities"}, "format": {"json"}, "formatversion": {"2"},
			"search": {name}, "language": {lang}, "uselang": {lang}, "type": {"item"}, "limit": {"5"},
		}, &response)
		if err != nil {
			return nil, err
		}
		strong := false
		for _, item := range response.Search {
			result := wdSearchResult{ID: item.ID, Label: item.Label, Description: item.Description, MatchType: item.Match.Type}
			results = append(results, result)
			if searchScore(result, []string{name}, city) >= 70 {
				strong = true
			}
		}
		if strong {
			break
		}
	}
	return results, nil
}

func (p *Wikimedia) fetchEntities(ctx context.Context, ids []string) ([]wdEntity, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var response wdEntitiesResponse
	err := p.getJSON(ctx, p.wikidata, url.Values{
		"action": {"wbgetentities"}, "format": {"json"}, "formatversion": {"2"},
		"ids": {strings.Join(ids, "|")}, "props": {"labels|aliases|descriptions|claims|sitelinks"},
		"languages": {"zh|zh-hant|zh-hans|ja|en"},
	}, &response)
	if err != nil {
		return nil, err
	}
	entities := make([]wdEntity, 0, len(ids))
	for _, id := range ids {
		if entity, ok := response.Entities[id]; ok && entity.ID != "" {
			entities = append(entities, entity)
		}
	}
	return entities, nil
}

func (p *Wikimedia) placePart(ctx context.Context, parent wdEntity, query string) (wdEntity, bool) {
	ids := claimEntityIDs(parent, "P527")
	if len(ids) == 0 {
		return wdEntity{}, false
	}
	entities, err := p.fetchEntities(ctx, ids)
	if err != nil {
		return wdEntity{}, false
	}
	keywords := placeSuffixKeywordsFor(query)
	if len(keywords) == 0 {
		return wdEntity{}, false
	}
	for _, entity := range entities {
		if claimString(entity, "P18") == "" || !hasCoordinates(entity) {
			continue
		}
		text := strings.ToLower(entityText(entity))
		for _, keyword := range keywords {
			if strings.Contains(text, strings.ToLower(keyword)) {
				return entity, true
			}
		}
	}
	return wdEntity{}, false
}

func (p *Wikimedia) imageForEntity(ctx context.Context, query media.Query, entity wdEntity) (media.Image, bool, error) {
	title := displayLabel(entity)
	if title == "" {
		title = query.Text
	}
	if file := claimString(entity, "P18"); file != "" {
		if image, ok, err := p.commonsImage(ctx, entity, title, file); err != nil || ok {
			return image, ok, err
		}
	}
	return p.pageImage(ctx, entity, title, query)
}

// Commons metadata values are not always strings (for example a numeric
// extension version), so decode leniently instead of failing the whole image
// response and reporting the image as unavailable.
type metadataValue string

func (v *metadataValue) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*v = metadataValue(text)
	}
	return nil
}

type extMetadata map[string]struct {
	Value metadataValue `json:"value"`
}

type commonsResponse struct {
	Query struct {
		Pages []struct {
			Title     string `json:"title"`
			ImageInfo []struct {
				ThumbURL       string      `json:"thumburl"`
				URL            string      `json:"url"`
				DescriptionURL string      `json:"descriptionurl"`
				Mime           string      `json:"mime"`
				Width          int         `json:"width"`
				Height         int         `json:"height"`
				ExtMetadata    extMetadata `json:"extmetadata"`
			} `json:"imageinfo"`
		} `json:"pages"`
	} `json:"query"`
}

func (p *Wikimedia) commonsImage(ctx context.Context, entity wdEntity, title, file string) (media.Image, bool, error) {
	if invalidImageName(file) {
		return media.Image{}, false, nil
	}
	var response commonsResponse
	err := p.getJSON(ctx, p.commons, url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"},
		"titles": {"File:" + file}, "prop": {"imageinfo"},
		"iiprop": {"url|size|mime|extmetadata"}, "iiurlwidth": {"1200"},
	}, &response)
	if err != nil {
		return media.Image{}, false, err
	}
	if len(response.Query.Pages) == 0 || len(response.Query.Pages[0].ImageInfo) == 0 {
		return media.Image{}, false, nil
	}
	info := response.Query.Pages[0].ImageInfo[0]
	if !validImageMime(info.Mime) || info.Width < 400 || info.Height < 250 {
		return media.Image{}, false, nil
	}
	imageURL := strings.TrimSpace(info.ThumbURL)
	if imageURL == "" {
		imageURL = strings.TrimSpace(info.URL)
	}
	if !wikimediaImageURL(imageURL) {
		return media.Image{}, false, nil
	}
	license := metadata(info.ExtMetadata, "LicenseShortName")
	if license == "" {
		license = "见来源页面"
	}
	author := stripHTML(metadata(info.ExtMetadata, "Artist"))
	if author == "" {
		author = "见来源页面"
	}
	return media.Image{
		UpstreamURL: imageURL, DirectImageURL: imageURL, SourcePageURL: info.DescriptionURL,
		Source: "wikimedia", MatchKind: media.MatchWikidataEntity, Author: author, License: license,
		LicenseURL: metadata(info.ExtMetadata, "LicenseUrl"), Title: title,
		Width: info.Width, Height: info.Height, Verified: true,
	}, true, nil
}

type wikipediaResponse struct {
	Query struct {
		Pages []struct {
			Title     string `json:"title"`
			Thumbnail *struct {
				Source string `json:"source"`
				Width  int    `json:"width"`
				Height int    `json:"height"`
			} `json:"thumbnail"`
		} `json:"pages"`
	} `json:"query"`
}

func (p *Wikimedia) pageImage(ctx context.Context, entity wdEntity, title string, query media.Query) (media.Image, bool, error) {
	if query.Kind == media.KindPlace && !hasCoordinates(entity) {
		return media.Image{}, false, nil
	}
	lang, pageTitle := wikipediaSitelink(entity)
	if pageTitle == "" {
		return media.Image{}, false, nil
	}
	endpoint, ok := p.wikipedia[lang]
	if !ok {
		return media.Image{}, false, nil
	}
	var response wikipediaResponse
	err := p.getJSON(ctx, endpoint, url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"},
		"titles": {pageTitle}, "prop": {"pageimages"}, "piprop": {"thumbnail"}, "pithumbsize": {"1200"},
	}, &response)
	if err != nil {
		return media.Image{}, false, err
	}
	if len(response.Query.Pages) == 0 || response.Query.Pages[0].Thumbnail == nil {
		return media.Image{}, false, nil
	}
	thumb := response.Query.Pages[0].Thumbnail
	if !wikimediaImageURL(thumb.Source) || invalidImageName(thumb.Source) || thumb.Width < 400 || thumb.Height < 250 {
		return media.Image{}, false, nil
	}
	pageURL := fmt.Sprintf("https://%s.wikipedia.org/wiki/%s", lang, url.PathEscape(strings.ReplaceAll(pageTitle, " ", "_")))
	return media.Image{
		UpstreamURL: thumb.Source, DirectImageURL: thumb.Source, SourcePageURL: pageURL,
		Source: "wikimedia", MatchKind: media.MatchWikipediaPageImage, Author: "见来源页面",
		License: "见来源页面", LicenseURL: pageURL, Title: title,
		Width: thumb.Width, Height: thumb.Height, Verified: true,
	}, true, nil
}

func (p *Wikimedia) Fetch(ctx context.Context, upstream string) ([]byte, string, error) {
	parsed, err := url.Parse(upstream)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return nil, "", fault.Invalid
	}
	if parsed.Hostname() != "upload.wikimedia.org" && parsed.Hostname() != "thumb.wikimedia.org" {
		return nil, "", fault.Invalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", fault.Invalid
	}
	req.Header.Set("User-Agent", mediaUserAgent)
	resp, err := p.raw.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch image: %w: %w", fault.Unavailable, ctx.Err())
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, "", fault.RateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fault.Unavailable
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, "", fault.Unavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("read image: %w: %w", fault.Unavailable, ctx.Err())
	}
	if len(data) == 0 || len(data) > maxImageBytes {
		return nil, "", fault.Unavailable
	}
	return data, contentType, nil
}

func (p *Wikimedia) getJSON(ctx context.Context, endpoint string, params url.Values, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return fault.Invalid
	}
	req.Header.Set("User-Agent", mediaUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.json.Do(req)
	if err != nil {
		return fmt.Errorf("wikimedia request: %w: %w", fault.Unavailable, ctx.Err())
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

func searchNames(query media.Query) []string {
	names := []string{query.LocalQuery, query.Text, stripPlaceSuffix(query.Text), toTraditional(query.Text), toTraditional(stripPlaceSuffix(query.Text))}
	seen := map[string]bool{}
	result := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if name == "" || seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, name)
		if len(result) == 4 {
			break
		}
	}
	return result
}

func searchScore(result wdSearchResult, names []string, city string) int {
	label := normalizeName(result.Label)
	if label == "" {
		return 0
	}
	score := 0
	for _, name := range names {
		normalized := normalizeName(name)
		if normalized == "" {
			continue
		}
		if label == normalized {
			score = 100
			break
		}
		if len([]rune(normalized)) >= 2 && (strings.Contains(label, normalized) || strings.Contains(normalized, label)) {
			if score < 70 {
				score = 70
			}
		}
	}
	if score == 0 {
		return 0
	}
	if city != "" && strings.Contains(normalizeName(result.Description), normalizeName(city)) {
		score += 5
	}
	if result.MatchType == "label" {
		score += 2
	}
	return score
}

func sortSearchResults(results []wdSearchResult, names []string, city string) {
	for index := 1; index < len(results); index++ {
		for current := index; current > 0; current-- {
			if searchScore(results[current], names, city) <= searchScore(results[current-1], names, city) {
				break
			}
			results[current], results[current-1] = results[current-1], results[current]
		}
	}
}

func rankEntities(entities []wdEntity, names []string, query media.Query) (wdEntity, bool) {
	var best wdEntity
	bestScore := -1000
	for _, entity := range entities {
		score := entityScore(entity, names, query)
		if score > bestScore {
			best, bestScore = entity, score
		}
	}
	if bestScore < 60 {
		return wdEntity{}, false
	}
	return best, true
}

func entityScore(entity wdEntity, names []string, query media.Query) int {
	score := 0
	for _, label := range entityLabels(entity) {
		normalized := normalizeName(label)
		for _, name := range names {
			candidate := normalizeName(name)
			if normalized == "" || candidate == "" {
				continue
			}
			if normalized == candidate {
				score = 100
				break
			}
			if len([]rune(candidate)) >= 2 && (strings.Contains(normalized, candidate) || strings.Contains(candidate, normalized)) && score < 70 {
				score = 70
			}
		}
		if score == 100 {
			break
		}
	}
	if score == 0 {
		return 0
	}
	if claimString(entity, "P18") != "" {
		score += 10
	}
	if hasCoordinates(entity) {
		score += 6
	}
	if query.City != "" {
		city := normalizeName(query.City)
		for _, description := range entityDescriptions(entity) {
			if city != "" && strings.Contains(normalizeName(description), city) {
				score += 5
				break
			}
		}
	}
	if query.Latitude != nil && hasCoordinates(entity) {
		latitude, longitude, _ := entityCoordinates(entity)
		distance := distanceKm(*query.Latitude, *query.Longitude, latitude, longitude)
		switch {
		case distance <= 2:
			score += 15
		case distance > 80:
			score -= 100
		}
	}
	return score
}

func entityLabels(entity wdEntity) []string {
	labels := make([]string, 0, len(entity.Labels)+8)
	for _, term := range entity.Labels {
		labels = append(labels, term.Value)
	}
	for _, terms := range entity.Aliases {
		for _, term := range terms {
			labels = append(labels, term.Value)
		}
	}
	return labels
}

func entityDescriptions(entity wdEntity) []string {
	descriptions := make([]string, 0, len(entity.Descriptions))
	for _, term := range entity.Descriptions {
		descriptions = append(descriptions, term.Value)
	}
	return descriptions
}

func entityText(entity wdEntity) string {
	return strings.Join(append(entityLabels(entity), entityDescriptions(entity)...), " ")
}

func displayLabel(entity wdEntity) string {
	for _, lang := range []string{"zh-hans", "zh", "zh-hant", "ja", "en"} {
		if term, ok := entity.Labels[lang]; ok && term.Value != "" {
			return term.Value
		}
	}
	for _, term := range entity.Labels {
		if term.Value != "" {
			return term.Value
		}
	}
	return ""
}

func wikipediaSitelink(entity wdEntity) (string, string) {
	for _, lang := range []string{"zh", "ja", "en"} {
		if link, ok := entity.Sitelinks[lang+"wiki"]; ok && link.Title != "" {
			return lang, link.Title
		}
	}
	return "", ""
}

func claimString(entity wdEntity, property string) string {
	for _, claim := range entity.Claims[property] {
		var value string
		if json.Unmarshal(claim.MainSnak.DataValue.Value, &value) == nil && value != "" {
			return value
		}
	}
	return ""
}

func claimEntityIDs(entity wdEntity, property string) []string {
	ids := make([]string, 0, len(entity.Claims[property]))
	for _, claim := range entity.Claims[property] {
		var value struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(claim.MainSnak.DataValue.Value, &value) == nil && value.ID != "" {
			ids = append(ids, value.ID)
		}
	}
	return ids
}

func hasCoordinates(entity wdEntity) bool {
	_, _, ok := entityCoordinates(entity)
	return ok
}

func entityCoordinates(entity wdEntity) (float64, float64, bool) {
	for _, claim := range entity.Claims["P625"] {
		var value struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		}
		if json.Unmarshal(claim.MainSnak.DataValue.Value, &value) == nil {
			return value.Latitude, value.Longitude, true
		}
	}
	return 0, 0, false
}

func distanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	const radians = math.Pi / 180
	latDelta := (lat2 - lat1) * radians
	lonDelta := (lon2 - lon1) * radians
	a := math.Sin(latDelta/2)*math.Sin(latDelta/2) + math.Cos(lat1*radians)*math.Cos(lat2*radians)*math.Sin(lonDelta/2)*math.Sin(lonDelta/2)
	return 2 * 6371 * math.Asin(math.Sqrt(a))
}

var placeSuffixes = []string{
	"公园", "公園", "市场", "市場", "博物馆", "博物館", "美术馆", "美術館",
	"动物园", "動物園", "水族馆", "水族館", "温泉街", "温泉", "溫泉",
	"神社", "寺院", "城堡", "运河", "運河", "机场", "機場", "车站", "車站",
	"塔", "寺", "湖", "山", "城",
}

var placeSuffixKeywords = map[string][]string{
	"公园": {"park", "公園", "パーク", "公园"}, "公園": {"park", "公園", "パーク", "公园"},
	"市场": {"market", "市場", "市场"}, "市場": {"market", "市場", "市场"},
	"博物馆": {"museum", "博物館", "博物馆"}, "博物館": {"museum", "博物館", "博物馆"},
	"美术馆": {"museum", "美術館", "美术馆"}, "美術館": {"museum", "美術館", "美术馆"},
	"动物园": {"zoo", "動物園", "动物园"}, "動物園": {"zoo", "動物園", "动物园"},
	"水族馆": {"aquarium", "水族館", "水族馆"}, "水族館": {"aquarium", "水族館", "水族馆"},
	"温泉街": {"onsen", "温泉"}, "温泉": {"onsen", "温泉"}, "溫泉": {"onsen", "温泉"},
	"神社": {"shrine", "神社", "大社"}, "寺院": {"temple", "寺"}, "城": {"castle", "城"},
	"城堡": {"castle", "城"}, "运河": {"canal", "運河", "运河"}, "運河": {"canal", "運河", "运河"},
	"机场": {"airport", "機場", "机场"}, "機場": {"airport", "機場", "机场"},
	"车站": {"station", "車站", "车站"}, "車站": {"station", "車站", "车站"},
	"塔": {"tower", "塔"}, "寺": {"temple", "寺"}, "湖": {"lake", "湖"}, "山": {"mountain", "山"},
}

func hasPlaceSuffix(value string) bool {
	return len(placeSuffixKeywords[placeSuffix(value)]) > 0
}

func stripPlaceSuffix(value string) string {
	if suffix := placeSuffix(value); suffix != "" {
		return strings.TrimSpace(strings.TrimSuffix(value, suffix))
	}
	return value
}

func placeSuffix(value string) string {
	for _, suffix := range placeSuffixes {
		if strings.HasSuffix(value, suffix) && len([]rune(value)) > len([]rune(suffix)) {
			return suffix
		}
	}
	return ""
}

func placeSuffixKeywordsFor(value string) []string {
	return placeSuffixKeywords[placeSuffix(value)]
}

func invalidImageName(value string) bool {
	lower := strings.ToLower(value)
	invalid := []string{"flag", "coat_of_arms", "coat of arms", "locator", "map", "logo", "emblem", "seal", "banner", "icon", ".svg"}
	for _, word := range invalid {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

func validImageMime(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "image/jpeg", "image/png", "image/webp":
		return true
	}
	return false
}

func wikimediaImageURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return false
	}
	return parsed.Hostname() == "upload.wikimedia.org" || parsed.Hostname() == "thumb.wikimedia.org"
}

func hasCJK(value string) bool {
	for _, char := range value {
		if unicode.In(char, unicode.Han, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

func normalizeName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = toSimplified(value)
	var builder strings.Builder
	for _, char := range value {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			builder.WriteRune(char)
		}
	}
	return builder.String()
}

var variantPairs = [][2]rune{
	{'别', '別'}, {'恋', '戀'}, {'园', '園'}, {'乐', '樂'}, {'馆', '館'}, {'场', '場'}, {'观', '觀'},
	{'电', '電'}, {'视', '視'}, {'狱', '獄'}, {'条', '條'}, {'岁', '歲'}, {'机', '機'},
	{'缆', '纜'}, {'车', '車'}, {'门', '門'}, {'岛', '島'}, {'广', '廣'}, {'滨', '濱'}, {'泽', '澤'},
	{'冈', '岡'}, {'龟', '龜'}, {'龙', '龍'}, {'马', '馬'}, {'鸟', '鳥'}, {'鱼', '魚'}, {'银', '銀'},
	{'铁', '鐵'}, {'长', '長'}, {'万', '萬'}, {'与', '與'}, {'为', '為'}, {'这', '這'}, {'后', '後'},
	{'湾', '灣'}, {'县', '縣'}, {'乡', '鄉'}, {'镇', '鎮'}, {'庄', '莊'}, {'庆', '慶'}, {'兴', '興'},
	{'华', '華'}, {'国', '國'}, {'图', '圖'}, {'书', '書'}, {'温', '溫'}, {'汤', '湯'}, {'岭', '嶺'},
	{'峡', '峽'}, {'饭', '飯'}, {'团', '團'}, {'导', '導'}, {'览', '覽'}, {'见', '見'}, {'贝', '貝'},
	{'页', '頁'}, {'风', '風'}, {'飞', '飛'}, {'验', '驗'}, {'体', '體'}, {'发', '發'}, {'现', '現'},
	{'实', '實'}, {'际', '際'}, {'边', '邊'}, {'达', '達'}, {'运', '運'}, {'连', '連'}, {'进', '進'},
	{'远', '遠'}, {'选', '選'}, {'适', '適'}, {'遗', '遺'}, {'锦', '錦'}, {'队', '隊'}, {'阳', '陽'},
	{'阴', '陰'}, {'陆', '陸'}, {'险', '險'}, {'难', '難'}, {'雾', '霧'}, {'韩', '韓'}, {'顺', '順'},
	{'须', '須'}, {'预', '預'}, {'领', '領'}, {'频', '頻'}, {'题', '題'}, {'颜', '顏'},
}

func toTraditional(value string) string {
	return strings.Map(func(char rune) rune {
		for _, pair := range variantPairs {
			if char == pair[0] {
				return pair[1]
			}
		}
		return char
	}, value)
}

func toSimplified(value string) string {
	return strings.Map(func(char rune) rune {
		for _, pair := range variantPairs {
			if char == pair[1] {
				return pair[0]
			}
		}
		return char
	}, value)
}

var htmlTags = regexp.MustCompile(`<[^>]*>`)

func metadata(values extMetadata, key string) string {
	value, ok := values[key]
	if !ok {
		return ""
	}
	return stripHTML(string(value.Value))
}

func stripHTML(value string) string {
	value = htmlTags.ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	value = strings.Join(strings.Fields(value), " ")
	if runes := []rune(value); len(runes) > 200 {
		value = string(runes[:200])
	}
	return value
}
