// Package media resolves attributed destination and place images from a
// verified geography source, with an optional stock fallback for destination
// covers only. Content handles are short-lived; verified Wikimedia images may
// be returned as direct browser URLs when the image CDN is not reachable from
// the server.
package media

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type Kind string

const (
	KindPlace       Kind = "place"
	KindDestination Kind = "destination"
	KindActivity    Kind = "activity"
	KindLodging     Kind = "lodging"
)

type MatchKind string

const (
	MatchWikidataEntity     MatchKind = "wikidata_entity"
	MatchWikipediaPageImage MatchKind = "wikipedia_page_image"
	MatchCommonsSearch      MatchKind = "commons_search"
	MatchPexelsSearch       MatchKind = "pexels_search"
	MatchPixabaySearch      MatchKind = "pixabay_search"
)

// Query carries the place context needed to resolve a specific attraction,
// rather than treating a keyword match as verification.
type Query struct {
	Text       string
	Kind       Kind
	Limit      int
	City       string
	Country    string
	LocalQuery string
	PlaceID    string
	Latitude   *float64
	Longitude  *float64
}

// Image is provider output. UpstreamURL stays internal and is never serialized.
type Image struct {
	ID             string
	UpstreamURL    string
	DirectImageURL string
	SourcePageURL  string
	Source         string
	MatchKind      MatchKind
	Author         string
	License        string
	LicenseURL     string
	Title          string
	Width          int
	Height         int
	// Verified means the provider matched a specific place or destination
	// entity, not just keywords.
	Verified bool
}

// Candidate is an API-safe image reference with either a same-origin content
// path or a provider-controlled direct URL.
type Candidate struct {
	Image
	ImagePath string
}

type Provider interface {
	Search(context.Context, Query) ([]Image, error)
	Fetch(context.Context, string) ([]byte, string, error)
}

type entry struct {
	image       Image
	expires     time.Time
	data        []byte
	contentType string
}

type searchEntry struct {
	images  []Image
	expires time.Time
}

type Service struct {
	primary          Provider
	fallback         Provider
	mu               sync.Mutex
	entries          map[string]*entry
	order            []string
	max              int
	ttl              time.Duration
	searches         map[string]searchEntry
	search           []string
	now              func() time.Time
	primaryDownUntil time.Time
}

func New(primary Provider, fallbacks ...Provider) (*Service, error) {
	if primary == nil {
		return nil, fault.Invalid
	}
	var fallback Provider
	for _, candidate := range fallbacks {
		if candidate != nil {
			fallback = candidate
			break
		}
	}
	return &Service{
		primary: primary, fallback: fallback,
		entries: make(map[string]*entry), max: 1024, ttl: 6 * time.Hour,
		searches: make(map[string]searchEntry), now: time.Now,
	}, nil
}

func (s *Service) Search(ctx context.Context, query Query) ([]Candidate, error) {
	if err := normalizeQuery(&query); err != nil {
		return nil, err
	}
	if query.Kind == KindActivity || query.Kind == KindLodging {
		// Transit and lodging rows use local UI icons; keyword photos are not useful.
		return nil, nil
	}
	key := searchKey(query)
	if images, ok := s.cachedSearch(key); ok {
		return s.candidates(images, query.Limit), nil
	}

	var images []Image
	var primaryErr error
	if query.Kind == KindDestination && s.fallback != nil {
		stockQuery := query
		if stockQuery.Limit < 10 {
			stockQuery.Limit = 10
		}
		stock, err := s.fallback.Search(ctx, stockQuery)
		if err == nil {
			sort.SliceStable(stock, func(left, right int) bool { return coverScore(stock[left]) > coverScore(stock[right]) })
			for _, image := range stock {
				if stockDestinationMatch(query, image) {
					images = append(images, image)
					if len(images) == query.Limit {
						break
					}
				}
			}
		}
	}
	if len(images) == 0 {
		// The verified source can be unreachable in some networks. Bound it and
		// skip it for a short cooldown so later rows do not each pay the timeout.
		s.mu.Lock()
		primaryDown := s.now().Before(s.primaryDownUntil)
		s.mu.Unlock()
		if !primaryDown {
			primaryCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			images, primaryErr = s.primary.Search(primaryCtx, query)
			cancel()
			if primaryErr != nil && errors.Is(primaryErr, fault.Unavailable) {
				s.mu.Lock()
				s.primaryDownUntil = s.now().Add(2 * time.Minute)
				s.mu.Unlock()
			}
		}
	}
	// A specific attraction is never represented by a keyword-matched stock
	// photo: Pixabay tags are not evidence that the picture shows that venue.
	// Wikimedia/Wikidata verification is required; otherwise the UI shows the
	// neutral "no verified photo" placeholder. Destination covers may still use
	// an explicitly labelled stock image.
	if primaryErr != nil && len(images) == 0 {
		// Images are optional: one source being unavailable must not turn a
		// place into an error card. Bad queries and rate limits stay visible.
		if !errors.Is(primaryErr, fault.Unavailable) {
			return nil, primaryErr
		}
		return []Candidate{}, nil
	}

	candidates := s.candidates(images, query.Limit)
	if len(candidates) == 0 {
		// Keep misses retryable: a provider outage must not pin an empty image
		// result for the whole cache TTL.
		return candidates, nil
	}
	s.storeSearch(key, images)
	return candidates, nil
}

// Prefer destination/travel imagery over a keyword match such as ice cream.
func coverScore(image Image) int {
	text := strings.ToLower(image.Title + " " + image.SourcePageURL)
	score := 0
	for _, term := range []string{
		"travel", "landscape", "scenery", "city", "skyline", "architecture", "temple",
		"shrine", "mountain", "river", "lake", "sea", "sky", "night", "view",
		"bridge", "park", "garden", "street", "monument", "castle", "sunset",
	} {
		if strings.Contains(text, term) {
			score += 2
		}
	}
	for _, term := range []string{"food", "dessert", "ice cream", "cake", "restaurant", "people", "portrait", "animal"} {
		if strings.Contains(text, term) {
			score -= 3
		}
	}
	return score
}

func (s *Service) Content(ctx context.Context, id string) ([]byte, string, error) {
	if id == "" || len(id) > 64 {
		return nil, "", fault.NotFound
	}
	s.mu.Lock()
	item := s.entries[id]
	if item != nil && s.now().After(item.expires) {
		delete(s.entries, id)
		item = nil
	}
	s.mu.Unlock()
	if item == nil {
		return nil, "", fault.NotFound
	}
	if len(item.data) > 0 {
		return item.data, item.contentType, nil
	}
	data, contentType, err := s.primary.Fetch(ctx, item.image.UpstreamURL)
	if err != nil && s.fallback != nil {
		data, contentType, err = s.fallback.Fetch(ctx, item.image.UpstreamURL)
	}
	if err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	if current := s.entries[id]; current != nil {
		current.data = data
		current.contentType = contentType
	}
	s.mu.Unlock()
	return data, contentType, nil
}

// FetchBySource fetches a persisted image through the provider that produced
// it. It is used after a restart, when the in-memory content handle is gone but
// the selected image identity must stay the same.
func (s *Service) FetchBySource(ctx context.Context, source, upstream string) ([]byte, string, error) {
	upstream = strings.TrimSpace(upstream)
	if upstream == "" {
		return nil, "", fault.Invalid
	}
	switch source {
	case "pexels", "pixabay":
		if s.fallback != nil {
			return s.fallback.Fetch(ctx, upstream)
		}
	case "wikimedia":
		if s.primary != nil {
			return s.primary.Fetch(ctx, upstream)
		}
	}
	if s.primary != nil {
		data, contentType, err := s.primary.Fetch(ctx, upstream)
		if err == nil {
			return data, contentType, nil
		}
	}
	if s.fallback != nil {
		return s.fallback.Fetch(ctx, upstream)
	}
	return nil, "", fault.Unavailable
}

func (s *Service) candidates(images []Image, limit int) []Candidate {
	candidates := make([]Candidate, 0, len(images))
	for _, image := range images {
		if image.SourcePageURL == "" {
			continue
		}
		if image.DirectImageURL != "" && validDirectImageURL(image.DirectImageURL) {
			image.ID, _ = handle()
			candidates = append(candidates, Candidate{Image: image, ImagePath: image.DirectImageURL})
		} else {
			if image.UpstreamURL == "" {
				continue
			}
			id, err := handle()
			if err != nil {
				return candidates
			}
			image.ID = id
			s.store(&entry{image: image, expires: s.now().Add(s.ttl)})
			candidates = append(candidates, Candidate{Image: image, ImagePath: "/media/images/" + id})
		}
		if len(candidates) == limit {
			break
		}
	}
	return candidates
}

func (s *Service) cachedSearch(key string) ([]Image, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.searches[key]
	if !ok {
		return nil, false
	}
	if s.now().After(item.expires) {
		delete(s.searches, key)
		return nil, false
	}
	return append([]Image(nil), item.images...), true
}

func (s *Service) storeSearch(key string, images []Image) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.search) >= 512 {
		oldest := s.search[0]
		s.search = s.search[1:]
		delete(s.searches, oldest)
	}
	s.searches[key] = searchEntry{images: append([]Image(nil), images...), expires: s.now().Add(30 * time.Minute)}
	s.search = append(s.search, key)
}

func (s *Service) store(item *entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) >= s.max {
		oldest := s.order[0]
		s.order = s.order[1:]
		delete(s.entries, oldest)
	}
	s.entries[item.image.ID] = item
	s.order = append(s.order, item.image.ID)
}

func handle() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

func normalizeQuery(query *Query) error {
	query.Text = strings.TrimSpace(query.Text)
	query.City = strings.TrimSpace(query.City)
	query.Country = strings.ToUpper(strings.TrimSpace(query.Country))
	query.LocalQuery = strings.TrimSpace(query.LocalQuery)
	query.PlaceID = strings.TrimSpace(query.PlaceID)
	if query.Text == "" || len([]rune(query.Text)) > 80 || len([]rune(query.City)) > 80 ||
		len([]rune(query.LocalQuery)) > 80 || len([]rune(query.PlaceID)) > 120 {
		return fault.Invalid
	}
	if query.Country != "" && (len(query.Country) != 2 || !isLetters(query.Country)) {
		return fault.Invalid
	}
	if query.Kind == "" {
		query.Kind = KindPlace
	}
	switch query.Kind {
	case KindPlace, KindDestination, KindActivity, KindLodging:
	default:
		return fault.Invalid
	}
	if query.Limit < 1 || query.Limit > 10 {
		return fault.Invalid
	}
	if (query.Latitude == nil) != (query.Longitude == nil) {
		return fault.Invalid
	}
	if query.Latitude != nil && (*query.Latitude < -90 || *query.Latitude > 90 || *query.Longitude < -180 || *query.Longitude > 180) {
		return fault.Invalid
	}
	return nil
}

func searchKey(query Query) string {
	latitude, longitude := "", ""
	if query.Latitude != nil {
		latitude = formatCoordinate(*query.Latitude)
		longitude = formatCoordinate(*query.Longitude)
	}
	return strings.Join([]string{
		string(query.Kind), query.Text, query.City, query.Country, query.LocalQuery, query.PlaceID, latitude, longitude,
	}, "\x00")
}

func formatCoordinate(value float64) string {
	return strconv.FormatFloat(value, 'f', 6, 64)
}

func isLetters(value string) bool {
	for _, char := range value {
		if !unicode.IsLetter(char) {
			return false
		}
	}
	return true
}

func validDirectImageURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return false
	}
	switch parsed.Hostname() {
	case "upload.wikimedia.org", "thumb.wikimedia.org":
		return true
	}
	return false
}

// Stock images are allowed only for destination covers, and only when the
// destination name appears in the provider's title, tags or source slug.
func stockDestinationMatch(query Query, image Image) bool {
	// Stock tags are usually English. The API layer supplies LocalQuery with
	// the geocoder's English name for local-language requests, so relevance is
	// still checked instead of accepting an arbitrary result.
	text := strings.ToLower(image.Title + " " + image.SourcePageURL)
	for _, candidate := range []string{query.LocalQuery, query.Text} {
		for _, token := range textTokens(candidate) {
			if strings.Contains(text, token) && (len([]rune(token)) >= 3 || hasCJK(token)) {
				return true
			}
		}
	}
	return false
}

func hasCJK(value string) bool {
	for _, char := range value {
		if unicode.In(char, unicode.Han, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

func textTokens(value string) []string {
	generic := map[string]bool{
		"the": true, "and": true, "city": true, "travel": true, "tourism": true,
		"landscape": true, "nature": true, "photo": true, "photos": true,
		"asia": true, "destination": true, "trip": true, "place": true,
		"garden": true, "park": true, "temple": true, "shrine": true, "museum": true,
		"castle": true, "bridge": true, "lake": true, "mountain": true, "river": true,
		"street": true, "market": true, "hotel": true, "restaurant": true,
		"station": true, "airport": true, "town": true, "village": true,
		"island": true, "beach": true, "forest": true, "waterfall": true,
		"tower": true, "palace": true, "square": true, "district": true,
		"county": true, "province": true, "china": true, "japan": true,
	}
	fields := strings.FieldsFunc(strings.ToLower(value), func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	})
	tokens := make([]string, 0, len(fields))
	for _, field := range fields {
		if !generic[field] {
			tokens = append(tokens, field)
		}
	}
	return tokens
}
