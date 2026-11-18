// Package placelookup turns itinerary labels into ranked, typed map points.
// It owns query expansion and relevance ranking so the AI plan, user-added
// stops and manual retry all resolve through one rule set.
package placelookup

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/places"
)

type Kind string

const (
	KindPlace   Kind = "place"
	KindTransit Kind = "transit"
	KindGeneric Kind = "generic"
)

// Precision separates an exact venue from a parent scenic area, a city
// reference and a genuinely unresolved stop. A city reference is never
// reported as an exact match.
type Precision string

const (
	PrecisionExact      Precision = "exact"
	PrecisionEntrance   Precision = "entrance"
	PrecisionArea       Precision = "area"
	PrecisionCity       Precision = "city"
	PrecisionUnresolved Precision = "unresolved"
	PrecisionGeneric    Precision = "generic"
)

type Subject struct {
	Key          string
	Label        string
	Kind         Kind
	City         string
	Country      string
	Destinations []string
	// Anchors are optional destination coordinates already known to the client.
	Anchors []geo.Coordinate
}

type Point struct {
	SubjectKey  string
	Label       string
	Kind        Kind
	PlaceID     string
	Name        string
	Address     string
	Source      string
	CountryCode string
	Coordinate  *geo.Coordinate
	Precision   Precision
	Confirmed   bool
}

type Searcher interface {
	Search(context.Context, string, string, string, int) ([]places.Place, error)
}

type Translator interface {
	Translate(context.Context, string, string, string) (string, error)
}

type Service struct {
	searcher       Searcher
	fallbacks      []Searcher
	translator     Translator
	mu             sync.Mutex
	anchors        map[string]anchorEntry
	anchorInflight map[string]*anchorCall
}

type anchorEntry struct {
	points  []geo.Coordinate
	expires time.Time
}

type anchorCall struct {
	done   chan struct{}
	points []geo.Coordinate
}

func New(searcher Searcher, translator Translator) *Service {
	return &Service{
		searcher: searcher, translator: translator,
		anchors: map[string]anchorEntry{}, anchorInflight: map[string]*anchorCall{},
	}
}

// SetFallback installs a source that is only asked after the primary chain
// fails. Multiple fallbacks are tried in order, so a fast encyclopedic source
// can answer before a rate-limited public geocoder.
func (s *Service) SetFallback(fallback Searcher) {
	s.SetFallbacks(fallback)
}

func (s *Service) SetFallbacks(fallbacks ...Searcher) {
	s.fallbacks = nil
	for _, fallback := range fallbacks {
		if fallback != nil {
			s.fallbacks = append(s.fallbacks, fallback)
		}
	}
}

const (
	maxQueries    = 7
	resolveBudget = 55 * time.Second
	minScore      = 35
)

type candidate struct {
	place      places.Place
	query      string
	city       string
	parent     bool
	translated bool
	score      int
	precision  Precision
}

func (s *Service) Resolve(ctx context.Context, subject Subject) (Point, error) {
	subject.Label = cleanLabel(subject.Label)
	subject.City = strings.TrimSpace(subject.City)
	subject.Country = strings.ToUpper(strings.TrimSpace(subject.Country))
	point := Point{SubjectKey: subject.Key, Label: subject.Label, Kind: subject.Kind}
	if subject.Kind == KindGeneric || subject.Label == "" {
		point.Precision = PrecisionGeneric
		return point, nil
	}
	if subject.Kind == "" {
		point.Kind = KindPlace
	}
	if s.searcher == nil {
		return point, fault.Unavailable
	}

	// A provider that stalls must not overrun the HTTP request budget: the
	// deadline is enforced by context, not only by checks between queries.
	resolveCtx, cancel := context.WithTimeout(ctx, resolveBudget)
	defer cancel()
	ctx = resolveCtx

	anchors := s.destinationAnchors(ctx, subject)
	candidates := make([]candidate, 0, 12)
	seen := map[string]bool{}
	var lastErr error
	deadline := time.Now().Add(resolveBudget)
	search := func(queries []query) {
		for index, query := range queries {
			if index >= maxQueries || time.Now().After(deadline) {
				return
			}
			key := strings.ToLower(query.text) + "\x00" + strings.ToLower(query.city) + "\x00" + subject.Country
			if seen[key] {
				continue
			}
			seen[key] = true
			searchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			found, err := s.searcher.Search(searchCtx, query.text, query.city, subject.Country, 5)
			cancel()
			if err != nil {
				if errors.Is(err, fault.Invalid) {
					continue
				}
				lastErr = err
				continue
			}
			for _, place := range found {
				ranked, ok := rank(subject, query, place, anchors)
				if ok {
					candidates = append(candidates, ranked)
				}
			}
			if best := bestCandidate(candidates); best != nil && best.score >= 70 {
				return
			}
		}
	}
	search(localQueries(subject))
	if needsFallback(candidates, lastErr) {
		if extra := s.fallbackCandidates(ctx, subject, anchors); len(extra) > 0 {
			candidates = append(candidates, extra...)
		}
	}
	if best := bestCandidate(candidates); best == nil || best.score < minScore {
		// The region source is the main chain, which now includes Wikipedia,
		// so a Photon outage must not block a credible scenic-area fallback.
		if region := s.regionFallback(ctx, subject, anchors); region != nil {
			candidates = append(candidates, *region)
		}
	}
	if len(candidates) == 0 {
		if lastErr != nil {
			return point, lastErr
		}
		point.Precision = PrecisionUnresolved
		return point, nil
	}
	best := bestCandidate(candidates)
	if best == nil || (best.score < minScore && best.precision != PrecisionExact) {
		if lastErr != nil {
			return point, lastErr
		}
		point.Precision = PrecisionUnresolved
		return point, nil
	}
	coordinate := best.place.Coordinate
	point.PlaceID = best.place.ID
	point.Name = best.place.Name
	point.Address = best.place.Address
	point.Source = best.place.Source
	point.CountryCode = best.place.CountryCode
	point.Coordinate = &coordinate
	point.Precision = best.precision
	return point, nil
}

func bestCandidate(candidates []candidate) *candidate {
	if len(candidates) == 0 {
		return nil
	}
	sorted := append([]candidate(nil), candidates...)
	sort.SliceStable(sorted, func(left, right int) bool { return sorted[left].score > sorted[right].score })
	return &sorted[0]
}

type query struct {
	text       string
	city       string
	parent     bool
	translated bool
}

func localQueries(subject Subject) []query {
	bases := queryBases(subject.Label, subject.City, subject.Destinations)
	cities := cityCandidates(subject.City)
	queries := make([]query, 0, 9)
	seen := map[string]bool{}
	add := func(text, city string, isParent bool) {
		text, city = strings.TrimSpace(text), strings.TrimSpace(city)
		if text == "" {
			return
		}
		key := strings.ToLower(text) + "\x00" + strings.ToLower(city)
		if seen[key] {
			return
		}
		seen[key] = true
		queries = append(queries, query{text: text, city: city, parent: isParent})
	}
	// The exact venue name with the trip's own administrative area is the
	// strongest signal. Broader levels follow only when the exact pair misses.
	for _, base := range bases {
		for _, city := range cities {
			add(base, city, base != subject.Label)
		}
	}
	for _, base := range bases {
		add(base, "", base != subject.Label)
	}
	return queries
}

func queryBases(label, city string, destinations []string) []string {
	bases := []string{label}
	if stationLabel(label) {
		// The gazetteer often stores 郴州西站 without the suffix, or as the
		// nearby 郴州西 stop. Try the exact station name and the stripped name
		// before the city itself, which is only a reference.
		for _, suffix := range []string{"国际机场", "机场", "火车站", "高铁站", "车站", "站"} {
			if trimmed := strings.TrimSuffix(label, suffix); trimmed != label && len([]rune(trimmed)) >= 2 {
				bases = append(bases, trimmed)
				break
			}
		}
	}
	// A destination-qualified label repeats the region: 资兴东江镇 inside a
	// trip that names 资兴. The remainder is the actual place name.
	for _, destination := range destinations {
		destination = cleanLabel(destination)
		if destination == "" || !strings.HasPrefix(label, destination) {
			continue
		}
		remainder := strings.TrimSpace(strings.TrimPrefix(label, destination))
		if len([]rune(remainder)) >= 2 {
			bases = append(bases, remainder)
		}
	}
	core := facilityCore(label)
	if core != "" && core != label {
		bases = append(bases, core)
	}
	// The label often repeats the city: 资兴东江镇 in a Zixing trip. The
	// remainder is the actual POI name and the better provider query.
	trimmedCity := strings.TrimSpace(city)
	for _, suffix := range []string{"市", "区", "县", "镇", "乡"} {
		trimmedCity = strings.TrimSuffix(trimmedCity, suffix)
	}
	if trimmedCity != "" && strings.HasPrefix(label, trimmedCity) {
		remainder := strings.TrimSpace(strings.TrimPrefix(label, trimmedCity))
		if len([]rune(remainder)) >= 2 {
			bases = append(bases, remainder)
		}
	}
	// A county-qualified town such as 资兴东江镇 is stored by OSM as
	// 东江街道. The administrative suffix itself marks the last 2-4 runes.
	runes := []rune(label)
	for _, suffix := range []string{"街道", "镇", "乡", "村"} {
		if strings.HasSuffix(label, suffix) && len(runes) > 4 {
			start := len(runes) - len([]rune(suffix)) - 2
			if start >= 0 {
				candidate := strings.TrimSpace(string(runes[start:]))
				if len([]rune(candidate)) >= 2 {
					bases = append(bases, candidate)
				}
			}
			break
		}
	}
	if entranceSuffix(label) {
		// For 小东江观雾栈道, querying the boardwalk name itself always misses;
		// the parent scenic-area name resolves first.
		core := facilityCore(label)
		for index, base := range bases {
			if base == core && index > 0 {
				copy(bases[1:index+1], bases[:index])
				bases[0] = core
				break
			}
		}
	}
	return bases
}

func stationLabel(label string) bool {
	for _, suffix := range []string{"国际机场", "机场", "火车站", "高铁站", "车站", "站"} {
		if strings.HasSuffix(strings.TrimSpace(label), suffix) {
			return true
		}
	}
	return false
}

// translatedQueries is a last resort: local names often exist only in the
// destination's script, so ask a translator for English and, in Japan, the
// Japanese name. It never runs on the fast path.
// regionFallback is the honest answer for a specific boardwalk or canyon that
// the gazetteer does not contain: pin the named scenic region from the trip's
// own destinations, cap it by distance, and label it as an area/entrance.
func (s *Service) regionFallback(ctx context.Context, subject Subject, anchors []geo.Coordinate) *candidate {
	if subject.Kind != KindPlace {
		return nil
	}
	labelCore := facilityCore(subject.Label)
	if labelCore == "" {
		labelCore = subject.Label
	}
	type regionQuery struct {
		text   string
		strong bool
	}
	queries := make([]regionQuery, 0, 4)
	seen := map[string]bool{}
	for _, destination := range subject.Destinations {
		for _, segment := range locationSegments(destination) {
			if seen[segment] || len([]rune(segment)) < 2 {
				continue
			}
			seen[segment] = true
			strong := sharedBigram(segment, labelCore) || sharedBigram(segment, subject.Label)
			if !strong && !naturalFeature(segment) {
				continue
			}
			queries = append(queries, regionQuery{text: segment, strong: strong})
		}
	}
	if len(queries) == 0 {
		return nil
	}
	sort.SliceStable(queries, func(left, right int) bool { return queries[left].strong && !queries[right].strong })
	var best *candidate
	for _, item := range queries {
		found, err := s.searcher.Search(ctx, item.text, subject.City, subject.Country, 3)
		if err != nil {
			continue
		}
		for _, place := range found {
			if place.ID == "" || !place.Coordinate.ValidGlobal() {
				continue
			}
			if subject.Country != "" && place.CountryCode != "" && !strings.EqualFold(place.CountryCode, subject.Country) {
				continue
			}
			if genericPlaceName(place.Name, subject.City) {
				continue
			}
			nearest, hasAnchor := nearestDistance(place.Coordinate, anchors)
			if !hasAnchor || nearest > 40 {
				continue
			}
			precision := PrecisionArea
			if entranceSuffix(subject.Label) {
				precision = PrecisionEntrance
			}
			score := 44
			if item.strong {
				score = 52
			}
			score -= int(math.Min(8, nearest/5))
			candidate := candidate{place: place, query: item.text, parent: true, score: score, precision: precision}
			if best == nil || candidate.score > best.score {
				copy := candidate
				best = &copy
			}
		}
	}
	return best
}

func locationSegments(value string) []string {
	value = strings.NewReplacer("（", " ", "）", " ", "(", " ", ")", " ").Replace(value)
	fields := strings.FieldsFunc(value, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	})
	result := make([]string, 0, len(fields)+2)
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if len([]rune(field)) >= 2 {
			result = append(result, field)
		}
	}
	return result
}

func sharedBigram(left, right string) bool {
	runes := []rune(left)
	for start := 0; start+1 < len(runes); start++ {
		if unicode.Is(unicode.Han, runes[start]) && unicode.Is(unicode.Han, runes[start+1]) && strings.Contains(right, string(runes[start:start+2])) {
			return true
		}
	}
	return false
}

func naturalFeature(value string) bool {
	for _, token := range []string{"湖", "江", "河", "山", "峡", "海", "岛", "泉", "森林", "公园", "景区", "风景区", "古镇", "古城", "水乡", "湿地", "谷"} {
		if strings.Contains(value, token) {
			return true
		}
	}
	return false
}

// fallbackCandidates asks the rate-limited fallback for at most two names:
// the label as written and, outside China, its English translation. This keeps
// a map-sized backfill inside the public geocoder's one-request-per-second
// policy instead of spending dozens of slots on every query variant.
func (s *Service) fallbackCandidates(ctx context.Context, subject Subject, anchors []geo.Coordinate) []candidate {
	if len(s.fallbacks) == 0 {
		return nil
	}
	bases := queryBases(subject.Label, subject.City, subject.Destinations)
	if len(bases) > 2 {
		bases = bases[:2]
	}
	cities := cityCandidates(subject.City)
	bestCity := ""
	if len(cities) > 1 {
		bestCity = cities[1]
	} else if len(cities) == 1 {
		bestCity = cities[0]
	}
	queryCandidate := func(searcher Searcher, text, city string, translated bool) []candidate {
		text, city = strings.TrimSpace(text), strings.TrimSpace(city)
		if text == "" {
			return nil
		}
		query := query{text: text, city: city, translated: translated}
		search := func() ([]places.Place, error) {
			searchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			return searcher.Search(searchCtx, text, city, subject.Country, 3)
		}
		found, err := search()
		if err != nil && ctx.Err() == nil {
			time.Sleep(400 * time.Millisecond)
			found, err = search()
		}
		if err != nil {
			return nil
		}
		result := make([]candidate, 0, len(found))
		for _, place := range found {
			if ranked, ok := rank(subject, query, place, anchors); ok {
				result = append(result, ranked)
			}
		}
		return result
	}
	tryAll := func(text, city string, translated bool) []candidate {
		for _, searcher := range s.fallbacks {
			if result := queryCandidate(searcher, text, city, translated); acceptable(result) {
				return result
			}
		}
		return nil
	}
	for _, base := range bases {
		if result := tryAll(base, bestCity, false); len(result) > 0 {
			return result
		}
	}
	if subject.Country != "" && subject.Country != "CN" && s.translator != nil {
		for _, target := range fallbackLanguages(subject.Country) {
			translated := s.translate(ctx, subject.Label, target)
			if translated == "" {
				continue
			}
			if result := tryAll(translated, bestCity, true); len(result) > 0 {
				return result
			}
		}
	}
	return nil
}

func acceptable(candidates []candidate) bool {
	best := bestCandidate(candidates)
	return best != nil && (best.score >= minScore || best.precision == PrecisionExact)
}

// needsFallback keeps a gazetteer area from ending the search for a named
// venue, and retries after a provider outage.
func needsFallback(candidates []candidate, lastErr error) bool {
	best := bestCandidate(candidates)
	if best == nil || best.score < 70 || lastErr != nil {
		return true
	}
	for _, item := range candidates {
		if item.place.Source == "open-meteo" {
			return true
		}
	}
	return false
}

func fallbackLanguages(country string) []string {
	if country == "JP" {
		// Japan's OSM entries usually carry the Japanese name even when the
		// English name is missing.
		return []string{"ja", "en"}
	}
	return []string{"en"}
}

func (s *Service) translate(ctx context.Context, text, target string) string {
	if s.translator == nil {
		return ""
	}
	translateCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	translated, err := s.translator.Translate(translateCtx, text, "zh", target)
	if err != nil {
		return ""
	}
	translated = strings.TrimSpace(translated)
	if translated == text || (target == "en" && hasHan(translated)) {
		return ""
	}
	return translated
}

func cityCandidates(city string) []string {
	result := make([]string, 0, 3)
	seen := map[string]bool{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		for _, suffix := range []string{"市", "区", "县", "镇", "乡"} {
			value = strings.TrimSuffix(value, suffix)
		}
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		result = append(result, value)
	}
	add(city)
	runes := []rune(strings.TrimSpace(city))
	if hasHan(city) && len(runes) > 3 {
		// Compound names such as 佛山顺德大良 name several levels. Provider
		// queries with an over-specific city string return nothing, so try
		// leading and trailing administrative fragments without a city table.
		for length := 2; length <= 4 && length < len(runes); length++ {
			add(string(runes[:length]))
			add(string(runes[len(runes)-length:]))
			if len(result) >= 4 {
				break
			}
		}
	}
	if len(result) > 4 {
		result = result[:4]
	}
	return result
}

func rank(subject Subject, query query, place places.Place, anchors []geo.Coordinate) (candidate, bool) {
	if place.ID == "" || place.Name == "" || !place.Coordinate.ValidGlobal() {
		return candidate{}, false
	}
	if subject.Country != "" && place.CountryCode != "" && !strings.EqualFold(place.CountryCode, subject.Country) {
		return candidate{}, false
	}
	if genericPlaceName(place.Name, query.city) {
		return candidate{}, false
	}
	score := nameScore(query.text, place.Name)
	if score < 20 {
		return candidate{}, false
	}
	if query.parent {
		score += 10
	}
	admin := adminScore(subject, query, place)
	nearest, hasAnchor := nearestDistance(place.Coordinate, anchors)
	if subject.City != "" && admin == 0 && score < 95 {
		// A keyword hit in another province is not a location match. A close
		// anchor keeps county-level POIs whose address omits the district.
		if !hasAnchor || nearest > 60 {
			return candidate{}, false
		}
	}
	score += admin
	if hasAnchor && !incompleteAnchors(subject, anchors) {
		limit := 120.0
		if subject.Kind == KindTransit || admin > 0 {
			// A matching administrative area outranks a distance check.
			limit = 600
		}
		if nearest > limit {
			return candidate{}, false
		}
		score -= int(math.Min(30, nearest/20))
	}
	if subject.Kind == KindTransit {
		if transitName(place.Name, place.Address) {
			score += 30
		} else {
			score -= 20
		}
	} else if commercialName(place.Name) && !commercialName(query.text) {
		// A hotel or shop named after a landmark is not the landmark. Without
		// this, "Eiffel Tower" ranks a hotel above Tour Eiffel.
		score -= 35
	}
	if len([]rune(matchNormalize(place.Name))) > 2*len([]rune(matchNormalize(query.text)))+6 &&
		!strings.Contains(matchNormalize(place.Name), matchNormalize(query.text)) {
		score -= 20
	}
	if extra := len(nameTokens(place.Name)) - len(nameTokens(query.text)) - 2; extra > 0 {
		score -= min(36, extra*18)
	}
	if gazetteerOnly(place) && len([]rune(subject.Label)) > 4 {
		// A city/town hit with the same name is weaker than a POI hit for a
		// multi-character venue name.
		score -= 20
	}
	if gazetteerOnly(place) && entranceSuffix(subject.Label) && matchNormalize(place.Name) != matchNormalize(subject.Label) {
		// 龙景 / 小东江 are villages with the same fragment; the scenic-area
		// fallback is more useful than that village centre.
		score -= 25
	}
	precision := classify(subject, query, place)
	if precision == PrecisionUnresolved {
		return candidate{}, false
	}
	return candidate{place: place, query: query.text, city: query.city, parent: query.parent, translated: query.translated, score: score, precision: precision}, true
}

func classify(subject Subject, query query, place places.Place) Precision {
	label, name := matchNormalize(subject.Label), matchNormalize(place.Name)
	if name == "" {
		return PrecisionUnresolved
	}
	if stationLabel(subject.Label) && gazetteerOnly(place) {
		return PrecisionUnresolved
	}
	if gazetteerOnly(place) {
		// Open-Meteo is a city gazetteer, not a venue database. Its hit is a
		// region reference even when the name matches exactly.
		return PrecisionArea
	}
	if name == label {
		return PrecisionExact
	}
	if query.text == subject.Label && (strings.Contains(name, label) || (hasHan(label) && strings.Contains(label, name) && len([]rune(name)) >= 2)) {
		return PrecisionExact
	}
	if query.translated && (matchNormalize(place.Name) == matchNormalize(query.text) || sharedWord(query.text, place.Name) >= 5) {
		return PrecisionExact
	}
	if stationLabel(subject.Label) && !transitName(place.Name, place.Address) && matchNormalize(place.Name) != matchNormalize(subject.Label) {
		// A city/area hit is not a station. Only keep it unresolved so a
		// manual pick or a later provider hit can fill the real platform.
		return PrecisionUnresolved
	}
	if query.city != "" && (normalize(query.city) == name || cityOnlyName(name, subject.City)) {
		if stationLabel(subject.Label) {
			// 郴州西站 is not 郴州市中心. Keep it unresolved rather than
			// pinning a station stop to the city centroid.
			return PrecisionUnresolved
		}
		if matchNormalize(subject.Label) != name && query.parent {
			if entranceSuffix(subject.Label) {
				return PrecisionEntrance
			}
			return PrecisionArea
		}
		if subject.Kind == KindTransit {
			return PrecisionCity
		}
		return PrecisionUnresolved
	}
	if query.parent {
		if subject.Kind == KindTransit {
			return PrecisionArea
		}
		if entranceSuffix(subject.Label) {
			return PrecisionEntrance
		}
		return PrecisionArea
	}
	return PrecisionArea
}

// incompleteAnchors means at least one destination failed to resolve. In that
// case distance is not reliable evidence (only Edinburgh may be known in a
// London + Edinburgh trip), so name and administrative checks decide.
func incompleteAnchors(subject Subject, anchors []geo.Coordinate) bool {
	seen := map[string]bool{}
	for _, destination := range subject.Destinations {
		destination = cleanLabel(destination)
		if destination != "" {
			seen[destination] = true
		}
	}
	return len(anchors) < len(seen)
}

func gazetteerOnly(place places.Place) bool {
	return place.Source == "open-meteo" && strings.Count(place.Address, " · ") <= 2
}

func cityOnlyName(name, city string) bool {
	normalizedCity := normalize(city)
	return normalizedCity != "" && (name == normalizedCity || strings.HasSuffix(name, "市") && strings.TrimSuffix(name, "市") == normalizedCity)
}

// sharedWord returns the length of the longest Latin word shared by both
// values. Proper nouns survive translation even when word order changes
// ("Eiffel Tower" -> "Tour Eiffel").
func sharedWord(left, right string) int {
	words := wordSet(right)
	longest := 0
	for _, field := range strings.FieldsFunc(strings.ToLower(left), func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	}) {
		if words[field] && len([]rune(field)) > longest {
			longest = len([]rune(field))
		}
	}
	return longest
}

func genericPlaceName(name, city string) bool {
	trimmed := strings.TrimSpace(name)
	for _, generic := range []string{"中国", "中國", "China", "中国 · 中国", "日本", "Japan"} {
		if strings.EqualFold(trimmed, generic) {
			return true
		}
	}
	if city != "" && normalize(trimmed) == normalize(city) {
		return false
	}
	return false
}

func commercialName(name string) bool {
	lower := strings.ToLower(name)
	for _, token := range []string{"hotel", "hostel", "inn", "resort", "apartment", "restaurant", "cafe", "shop", "store", "mall", "酒店", "宾馆", "旅馆", "民宿", "餐厅", "饭店", "商店", "超市"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func transitName(name, address string) bool {
	text := name + " " + address
	for _, token := range []string{"站", "机场", "车站", "高铁", "火车站", "station", "airport", "Station", "Airport", "駅", "空港"} {
		if strings.Contains(text, token) {
			return true
		}
	}
	return false
}

func nameScore(query, name string) int {
	left, right := matchNormalize(query), matchNormalize(name)
	if left == "" || right == "" {
		return 0
	}
	if left == right {
		return 100
	}
	if strings.Contains(right, left) || strings.Contains(left, right) {
		// A long business name can contain the landmark name as a suffix
		// ("Canopy by Hilton Paris Eiffel Tower"). Reward closeness in length
		// so the landmark itself outranks a venue named after it.
		difference := len([]rune(right)) - len([]rune(left))
		if difference < 0 {
			difference = -difference
		}
		score := 72 - min(30, difference*2)
		if score < 26 {
			score = 26
		}
		return score
	}
	score := 0
	for _, token := range nameTokens(query) {
		if token != "" && strings.Contains(right, token) {
			score += 22
		}
	}
	// CJK names have no word boundaries. Shared bigrams let 小东江 match
	// 东江湖 while still rejecting an unrelated single-character overlap.
	if hasHan(query) {
		shared := 0
		runes := []rune(query)
		for start := 0; start+1 < len(runes); start++ {
			if strings.Contains(right, string(runes[start:start+2])) {
				shared++
			}
		}
		if shared > 0 {
			score += 14 + shared*4
		}
	}
	if score > 60 {
		return 60
	}
	return score
}

func adminScore(subject Subject, query query, place places.Place) int {
	haystack := place.Name + " " + place.Address
	words := wordSet(haystack)
	score := 0
	seen := map[string]bool{}
	for _, city := range []string{subject.City, query.city} {
		for _, token := range adminTokens(city) {
			if seen[token] || !tokenPresent(haystack, words, token) {
				continue
			}
			seen[token] = true
			switch len([]rune(token)) {
			case 2:
				score += 12
			case 3:
				score += 16
			default:
				score += 20
			}
		}
	}
	if score > 40 {
		return 40
	}
	return score
}

func adminTokens(value string) []string {
	fields := strings.FieldsFunc(value, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	})
	tokens := make([]string, 0, len(fields)*3)
	seen := map[string]bool{}
	add := func(token string) {
		token = strings.ToLower(strings.TrimSpace(token))
		token = strings.TrimFunc(token, func(char rune) bool {
			return strings.ContainsRune("省市区县镇乡街道村", char)
		})
		if len([]rune(token)) < 2 || seen[token] {
			return
		}
		seen[token] = true
		tokens = append(tokens, token)
	}
	for _, field := range fields {
		add(field)
		runes := []rune(field)
		if hasHan(field) && len(runes) > 2 {
			for start := 0; start+2 <= len(runes); start++ {
				add(string(runes[start : start+2]))
			}
		}
	}
	return tokens
}

func nameTokens(value string) []string {
	fields := strings.FieldsFunc(strings.ToLower(value), func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char)
	})
	tokens := make([]string, 0, len(fields))
	for _, field := range fields {
		if len([]rune(field)) >= 2 {
			tokens = append(tokens, field)
		}
	}
	if len(tokens) == 0 && hasHan(value) {
		tokens = append(tokens, value)
	}
	return tokens
}

func tokenPresent(haystack string, words map[string]bool, token string) bool {
	if hasHan(token) {
		return strings.Contains(haystack, token)
	}
	return words[strings.ToLower(token)]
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

func normalize(value string) string {
	return strings.ToLower(strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			return char
		}
		return -1
	}, value))
}

// matchNormalize treats 镇, 街道, 乡 and 办事处 as the same administrative
// suffix. OSM often stores 东江街道 where the itinerary says 东江镇; the two
// name the same place.
func matchNormalize(value string) string {
	normalized := normalize(value)
	for _, suffix := range []string{"街道办事处", "街道", "办事处", "镇", "乡"} {
		normalized = strings.TrimSuffix(normalized, suffix)
	}
	return normalized
}

func hasHan(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}

func cleanLabel(value string) string {
	value = strings.TrimSpace(value)
	for {
		open := strings.IndexAny(value, "（(")
		if open < 0 {
			break
		}
		closeIndex := strings.IndexAny(value[open:], "）)")
		if closeIndex < 0 {
			value = strings.TrimSpace(value[:open])
			break
		}
		value = strings.TrimSpace(value[:open] + " " + value[open+closeIndex+1:])
	}
	return strings.Join(strings.Fields(value), " ")
}

var coreSuffixes = []string{
	"国际机场", "机场", "火车站", "高铁站", "车站", "站",
	"旅游区", "风景区", "景区", "游客中心", "服务中心",
	"观雾栈道", "栈道", "吊桥", "步行街", "水乡", "古镇", "古城", "古村",
	"峡谷", "瀑布", "观景台", "展望台", "缆车", "缆車", "游船码头", "码头",
	"一带", "一帶", "附近", "周边", "周邊", "门前", "門前", "门口", "門口", "旁边", "旁邊",
}

func facilityCore(value string) string {
	core := strings.TrimSpace(value)
	for _, prefix := range []string{"前往", "去往", "返回", "回到"} {
		core = strings.TrimSpace(strings.TrimPrefix(core, prefix))
	}
	for _, suffix := range []string{"东站", "西站", "南站", "北站"} {
		core = strings.TrimSpace(strings.TrimSuffix(core, suffix))
	}
	for _, suffix := range coreSuffixes {
		core = strings.TrimSpace(strings.TrimSuffix(core, suffix))
	}
	return core
}

func entranceSuffix(label string) bool {
	for _, suffix := range []string{"栈道", "入口", "游客中心", "观景台", "展望台", "缆车", "缆車", "吊桥", "步行街", "峡谷", "瀑布", "步道"} {
		if strings.HasSuffix(strings.TrimSpace(label), suffix) {
			return true
		}
	}
	return false
}

func nearestDistance(point geo.Coordinate, anchors []geo.Coordinate) (float64, bool) {
	best := math.Inf(1)
	for _, anchor := range anchors {
		distance := distanceKm(point, anchor)
		if distance < best {
			best = distance
		}
	}
	return best, !math.IsInf(best, 1)
}

func distanceKm(left, right geo.Coordinate) float64 {
	radians := math.Pi / 180
	latitudeDelta := (right.Latitude - left.Latitude) * radians
	longitudeDelta := (right.Longitude - left.Longitude) * radians
	a := math.Sin(latitudeDelta/2)*math.Sin(latitudeDelta/2) +
		math.Cos(left.Latitude*radians)*math.Cos(right.Latitude*radians)*math.Sin(longitudeDelta/2)*math.Sin(longitudeDelta/2)
	return 2 * 6371 * math.Asin(math.Sqrt(a))
}

func (s *Service) destinationAnchors(ctx context.Context, subject Subject) []geo.Coordinate {
	anchors := append([]geo.Coordinate(nil), subject.Anchors...)
	if subject.Kind == KindTransit || len(subject.Destinations) == 0 {
		// A station is often outside the destination city; distance filtering
		// would reject the correct endpoint. Exact-name matching is enough.
		return anchors
	}
	key := strings.ToLower(strings.Join(subject.Destinations, "\x00")) + "\x00" + subject.Country
	s.mu.Lock()
	entry, ok := s.anchors[key]
	if ok && time.Now().Before(entry.expires) {
		s.mu.Unlock()
		return append(anchors, entry.points...)
	}
	if call := s.anchorInflight[key]; call != nil {
		s.mu.Unlock()
		select {
		case <-call.done:
			return append(anchors, call.points...)
		case <-ctx.Done():
			return anchors
		}
	}
	call := &anchorCall{done: make(chan struct{})}
	s.anchorInflight[key] = call
	s.mu.Unlock()

	destinations := make([]string, 0, 3)
	for _, destination := range subject.Destinations {
		destination = cleanLabel(destination)
		if destination == "" {
			continue
		}
		destinations = append(destinations, destination)
		if len(destinations) == 3 {
			break
		}
	}
	points := make([]geo.Coordinate, len(destinations))
	var wait sync.WaitGroup
	for index, destination := range destinations {
		wait.Add(1)
		go func(index int, destination string) {
			defer wait.Done()
			search := func(searcher Searcher, text string) []places.Place {
				searchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				defer cancel()
				found, err := searcher.Search(searchCtx, text, "", subject.Country, 1)
				if err != nil {
					return nil
				}
				return found
			}
			found := search(s.searcher, destination)
			for _, fallback := range s.fallbacks {
				if len(found) > 0 {
					break
				}
				found = search(fallback, destination)
			}
			if len(found) == 0 && hasHan(destination) {
				if translated := s.translate(ctx, destination, "en"); translated != "" {
					found = search(s.searcher, translated)
				}
			}
			if len(found) > 0 {
				points[index] = found[0].Coordinate
			}
		}(index, destination)
	}
	wait.Wait()
	compact := make([]geo.Coordinate, 0, len(points))
	for _, point := range points {
		if point.ValidGlobal() && (point.Latitude != 0 || point.Longitude != 0) {
			compact = append(compact, point)
		}
	}
	s.mu.Lock()
	s.anchors[key] = anchorEntry{points: compact, expires: time.Now().Add(6 * time.Hour)}
	call.points = compact
	delete(s.anchorInflight, key)
	close(call.done)
	s.mu.Unlock()
	return append(anchors, compact...)
}
