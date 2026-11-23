// Package places resolves global place names with country/city context.
package places

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
)

type Place struct {
	ID          string
	Name        string
	Address     string
	Coordinate  geo.Coordinate
	CountryCode string
	Source      string
}

type Provider interface {
	Search(context.Context, string, string, string, int) ([]Place, error)
}

// Localizer optionally returns an English name for a local-language query.
type Localizer interface {
	Localize(context.Context, string, string, string) (string, error)
}

// Translator is a general fallback for providers that cannot return an
// English name for a local-language place.
type Translator interface {
	Translate(context.Context, string, string, string) (string, error)
}

type entry struct {
	places  []Place
	expires time.Time
}

type Service struct {
	providers  []Provider
	translator Translator
	mu         sync.Mutex
	cache      map[string]entry
	now        func() time.Time
	ttl        time.Duration
	max        int
}

func New(providers ...Provider) (*Service, error) {
	available := make([]Provider, 0, len(providers))
	for _, provider := range providers {
		if provider != nil {
			available = append(available, provider)
		}
	}
	if len(available) == 0 {
		return nil, fault.Invalid
	}
	return &Service{providers: available, cache: map[string]entry{}, now: time.Now, ttl: 24 * time.Hour, max: 512}, nil
}

func (s *Service) SetTranslator(translator Translator) {
	s.translator = translator
}

func (s *Service) Search(ctx context.Context, query, city, country string, limit int) ([]Place, error) {
	query, city = strings.TrimSpace(query), strings.TrimSpace(city)
	country = strings.ToUpper(strings.TrimSpace(country))
	if query == "" || len([]rune(query)) > 120 || len([]rune(city)) > 80 || (country != "" && len(country) != 2) || limit < 1 || limit > 10 {
		return nil, fault.Invalid
	}
	key := strings.ToLower(query) + "\x00" + strings.ToLower(city) + "\x00" + country + "\x00" + string(rune('0'+limit))
	s.mu.Lock()
	if cached, ok := s.cache[key]; ok && s.now().Before(cached.expires) {
		s.mu.Unlock()
		return cached.places, nil
	}
	s.mu.Unlock()
	// Providers are a coverage chain: a failure or an empty result in one
	// region must not stop the next source from answering. A fuzzy city hit
	// must not stop the chain either — otherwise 郴州西站 resolves to 郴州市
	// before the POI gazetteer is asked.
	var lastErr error
	responded, strong := false, false
	collected := make([]Place, 0, limit*3)
	for _, provider := range s.providers {
		found, err := provider.Search(ctx, query, city, country, limit)
		if err != nil {
			if errors.Is(err, fault.RateLimited) {
				return nil, err
			}
			lastErr = err
			continue
		}
		responded = true
		if len(found) == 0 {
			continue
		}
		collected = append(collected, found...)
		if strongMatch(found, query, city) {
			strong = true
			break
		}
	}
	result := dedupe(collected)
	if len(result) > limit*2 {
		result = result[:limit*2]
	}
	if lastErr != nil && !strong {
		// A provider outage must stay retryable. Returning a weak city hit
		// here would persist 郴州市 as if it were 郴州西站.
		return nil, lastErr
	}
	if len(result) == 0 {
		if !responded && lastErr != nil {
			return nil, lastErr
		}
		// Do not cache an empty result: a provider outage or a missing name
		// should be retryable instead of sticking for the full cache TTL.
		return []Place{}, nil
	}
	s.mu.Lock()
	if len(s.cache) >= s.max {
		for cacheKey := range s.cache {
			delete(s.cache, cacheKey)
			break
		}
	}
	s.cache[key] = entry{places: result, expires: s.now().Add(s.ttl)}
	s.mu.Unlock()
	return result, nil
}

// Localize prefers a provider's English name, then falls back to the first
// search result. It never invents a translation.
func (s *Service) Localize(ctx context.Context, query, city, country string) (string, error) {
	query, city = strings.TrimSpace(query), strings.TrimSpace(city)
	country = strings.ToUpper(strings.TrimSpace(country))
	if query == "" {
		return "", fault.Invalid
	}
	var lastErr error
	name := ""
	for _, provider := range s.providers {
		localizer, ok := provider.(Localizer)
		if !ok {
			continue
		}
		localized, err := localizer.Localize(ctx, query, city, country)
		if err != nil {
			lastErr = err
			continue
		}
		if localized = strings.TrimSpace(localized); localized != "" {
			name = localized
			if !containsHan(name) {
				return name, nil
			}
			break
		}
	}
	if name == "" {
		found, err := s.Search(ctx, query, city, country, 1)
		if err != nil {
			if lastErr != nil {
				return "", lastErr
			}
			return "", err
		}
		// A country hint can be wrong or the local gazetteer entry can be
		// missing; retry globally before giving up on a local image query.
		if len(found) == 0 && country != "" {
			found, err = s.Search(ctx, query, city, "", 1)
			if err != nil && lastErr != nil {
				return "", lastErr
			}
		}
		if len(found) != 0 {
			name = found[0].Name
		}
	}
	// Regions such as 新疆 may not be in the gazetteer at all; translate the
	// original query so image sources still receive an English search term.
	if name == "" && s.translator != nil && containsHan(query) {
		if translated, err := s.translator.Translate(ctx, query, "zh", "en"); err == nil && translated != "" {
			return translated, nil
		}
	}
	if containsHan(name) && s.translator != nil {
		if translated, err := s.translator.Translate(ctx, name, "zh", "en"); err == nil && translated != "" {
			return translated, nil
		}
	}
	return name, nil
}

func containsHan(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}

// strongMatch reports whether one provider already answered the named place
// itself, in the trip's administrative area. Only then is it safe to stop the
// provider chain; a same-name city or a far-away province keeps it going.
func strongMatch(found []Place, query, city string) bool {
	want := matchName(query)
	if want == "" {
		return false
	}
	for _, place := range found {
		if place.Source == "open-meteo" && len([]rune(query)) > 4 {
			// A gazetteer hit for a long named venue is usually a village or
			// district with the same name; keep looking for the POI itself.
			continue
		}
		if stationQuery(query) && !stationPlace(place.Name+" "+place.Address) {
			// 佛山站 must not stop the chain at 佛山市.
			continue
		}
		name := matchName(place.Name)
		if name == "" {
			continue
		}
		if name != want {
			// A more specific result ("Tokyo Tower" for "Tokyo") is strong.
			// A shorter result is only strong when it drops a facility suffix
			// ("郴州西" for "郴州西站"), not when it is just the city prefix
			// ("郴州市" for "郴州西站").
			if strings.Contains(name, want) {
				// more specific, keep
			} else if strings.Contains(want, name) {
				if len([]rune(want))-len([]rune(name)) > 1 {
					continue
				}
			} else {
				continue
			}
		}
		if city != "" && name != want && !adminPresent(city, place.Name+" "+place.Address) {
			continue
		}
		return true
	}
	return false
}

func stationQuery(value string) bool {
	value = strings.TrimSpace(value)
	for _, suffix := range []string{"国际机场", "机场", "火车站", "高铁站", "车站", "站"} {
		if strings.HasSuffix(value, suffix) {
			return true
		}
	}
	return false
}

func stationPlace(value string) bool {
	for _, token := range []string{"站", "机场", "车站", "station", "airport", "Station", "Airport", "駅", "空港"} {
		if strings.Contains(value, token) {
			return true
		}
	}
	return false
}

func matchName(value string) string {
	normalized := strings.ToLower(strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			return char
		}
		return -1
	}, value))
	for _, suffix := range []string{"街道办事处", "街道", "办事处", "镇", "乡", "市", "区", "县"} {
		normalized = strings.TrimSuffix(normalized, suffix)
	}
	return normalized
}

func adminPresent(city, haystack string) bool {
	lower := strings.ToLower(haystack)
	words := map[string]bool{}
	for _, field := range strings.FieldsFunc(lower, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	}) {
		words[field] = true
	}
	for _, field := range strings.FieldsFunc(strings.ToLower(city), func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	}) {
		field = strings.TrimFunc(field, func(char rune) bool {
			return strings.ContainsRune("省市区县镇乡街道村", char)
		})
		if len([]rune(field)) < 2 {
			continue
		}
		if containsHan(field) {
			runes := []rune(field)
			for start := 0; start+1 < len(runes); start++ {
				if strings.Contains(haystack, string(runes[start:start+2])) {
					return true
				}
			}
			continue
		}
		if words[field] {
			return true
		}
	}
	return false
}

func dedupe(values []Place) []Place {
	seen := make(map[string]bool, len(values))
	result := make([]Place, 0, len(values))
	for _, place := range values {
		key := place.ID
		if key == "" {
			key = place.Name + "\x00" + place.Address
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, place)
	}
	return result
}
