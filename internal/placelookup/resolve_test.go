package placelookup

import (
	"context"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/places"
)

type fakeSearcher map[string][]places.Place

func (f fakeSearcher) Search(_ context.Context, query, _ string, _ string, _ int) ([]places.Place, error) {
	return f[query], nil
}

type fakeTranslator map[string]string

func (f fakeTranslator) Translate(_ context.Context, text, _, target string) (string, error) {
	return f[text+"|"+target], nil
}

func place(id, name, address string, latitude, longitude float64) places.Place {
	return places.Place{
		ID: id, Name: name, Address: address, CountryCode: "CN",
		Coordinate: geo.Coordinate{Latitude: latitude, Longitude: longitude}, Source: "test",
	}
}

func TestResolveRanksAdministrativeArea(t *testing.T) {
	searcher := fakeSearcher{
		"清晖园": {
			place("wrong", "清晖园", "雄安新区 · 河北省 · 中国", 39.0303, 115.9601),
			place("right", "清晖园", "佛山市 · 广东省 · 中国", 22.8384, 113.2498),
		},
	}
	service := New(searcher, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "清晖园", Kind: KindPlace, City: "佛山顺德大良", Country: "CN",
		Anchors: []geo.Coordinate{{Latitude: 22.84, Longitude: 113.25}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "right" || point.Precision != PrecisionExact {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveUsesEntranceForParentScenicArea(t *testing.T) {
	searcher := fakeSearcher{
		"小东江": {place("river", "小东江", "资兴市 · 郴州市 · 湖南省 · 中国", 25.94, 113.23)},
	}
	service := New(searcher, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "小东江观雾栈道", Kind: KindPlace, City: "资兴", Country: "CN",
		Anchors: []geo.Coordinate{{Latitude: 25.98, Longitude: 113.24}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "river" || point.Precision != PrecisionEntrance {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveKeepsUnknownSubAttractionUnresolved(t *testing.T) {
	service := New(fakeSearcher{}, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "龙景峡谷", Kind: KindPlace, City: "资兴", Country: "CN",
		Anchors: []geo.Coordinate{{Latitude: 25.98, Longitude: 113.24}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.Precision != PrecisionUnresolved || point.Coordinate != nil {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveTranslatesOverseasNameOnlyAsFallback(t *testing.T) {
	searcher := fakeSearcher{
		"Shiroi Koibito Park": {{
			ID: "shiroi", Name: "Shiroi Koibito Park", Address: "Sapporo · Hokkaido · Japan",
			CountryCode: "JP", Coordinate: geo.Coordinate{Latitude: 43.0896, Longitude: 141.2766}, Source: "test",
		}},
	}
	translator := fakeTranslator{"白色恋人公园|en": "Shiroi Koibito Park", "札幌|en": "Sapporo"}
	service := New(searcher, translator)
	service.SetFallback(searcher)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "白色恋人公园", Kind: KindPlace, City: "札幌", Country: "JP",
		Anchors: []geo.Coordinate{{Latitude: 43.06, Longitude: 141.35}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "shiroi" || point.Precision != PrecisionExact {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveDistinguishesStationAndCityReference(t *testing.T) {
	searcher := fakeSearcher{
		"郴州西站": {
			{ID: "west", Name: "郴州西", Address: "郴州西站出发 · 郴州市 · 湖南省 · 中国", CountryCode: "CN",
				Coordinate: geo.Coordinate{Latitude: 25.7391, Longitude: 112.9645}, Source: "test"},
		},
	}
	service := New(searcher, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "郴州西站", Kind: KindTransit, City: "郴州", Country: "CN",
		Anchors: []geo.Coordinate{{Latitude: 25.77, Longitude: 113.02}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "west" || point.Precision != PrecisionExact {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolvePrefersLandmarkOverNamedBusiness(t *testing.T) {
	searcher := fakeSearcher{
		"Eiffel Tower": {
			{ID: "hotel", Name: "Canopy by Hilton Paris Eiffel Tower", Address: "Avenue d'Eylau · Paris · France", CountryCode: "FR",
				Coordinate: geo.Coordinate{Latitude: 48.8647, Longitude: 2.2852}, Source: "test"},
			{ID: "tower", Name: "Tour Eiffel", Address: "Avenue Anatole France · Paris · France", CountryCode: "FR",
				Coordinate: geo.Coordinate{Latitude: 48.8583, Longitude: 2.2945}, Source: "test"},
		},
	}
	service := New(searcher, fakeTranslator{"埃菲尔铁塔|en": "Eiffel Tower", "巴黎|en": "Paris"})
	service.SetFallback(searcher)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "埃菲尔铁塔", Kind: KindPlace, City: "巴黎", Country: "FR",
		Anchors: []geo.Coordinate{{Latitude: 48.86, Longitude: 2.35}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "tower" {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveRefusesCityCentroidForStation(t *testing.T) {
	searcher := fakeSearcher{
		"郴州": {place("city", "郴州", "郴州市 · 湖南 · 中国", 25.8, 113.03)},
	}
	service := New(searcher, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "郴州西站", Kind: KindTransit, City: "郴州", Country: "CN",
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.Precision != PrecisionUnresolved || point.Coordinate != nil {
		t.Fatalf("a station must not be replaced by its city centre: %+v", point)
	}
}

func TestResolveCallsEntranceAreaNotCity(t *testing.T) {
	searcher := fakeSearcher{
		"高椅岭": {place("hill", "高椅岭", "郴州市 · 湖南省 · 中国", 25.95, 113.2)},
	}
	service := New(searcher, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "高椅岭游客中心", Kind: KindTransit, City: "高椅岭", Country: "CN",
		Anchors: []geo.Coordinate{{Latitude: 25.95, Longitude: 113.2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "hill" || point.Precision == PrecisionCity {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveUsesRateLimitedFallbackOnceNamesTranslate(t *testing.T) {
	primary := fakeSearcher{}
	fallback := fakeSearcher{
		"British Museum": {{
			ID: "bm", Name: "British Museum", Address: "London · England · United Kingdom",
			CountryCode: "GB", Coordinate: geo.Coordinate{Latitude: 51.5193, Longitude: -0.1267}, Source: "nominatim",
		}},
	}
	service := New(primary, fakeTranslator{"大英博物馆|en": "British Museum"})
	service.SetFallback(fallback)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "大英博物馆", Kind: KindPlace, City: "伦敦", Country: "GB",
		Destinations: []string{"伦敦"}, Anchors: []geo.Coordinate{{Latitude: 51.5074, Longitude: -0.1278}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "bm" || point.Precision != PrecisionExact {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveDropsSameNameInAnotherProvinceWithoutAnchor(t *testing.T) {
	searcher := fakeSearcher{
		"Jigokudani": {{
			ID: "nagano", Name: "Jigokudani Monkey Park", Address: "Nagano · Japan", CountryCode: "JP",
			Coordinate: geo.Coordinate{Latitude: 36.73, Longitude: 138.46}, Source: "test",
		}},
	}
	service := New(searcher, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "Jigokudani", Kind: KindPlace, City: "Noboribetsu", Country: "JP",
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.Precision != PrecisionUnresolved {
		t.Fatalf("point = %+v", point)
	}
}

func TestResolveTownMatchedAsArea(t *testing.T) {
	searcher := fakeSearcher{
		"东江镇": {place("town", "东江镇", "资兴市 · 郴州市 · 湖南省 · 中国", 25.96, 113.25)},
	}
	service := New(searcher, nil)
	point, err := service.Resolve(context.Background(), Subject{
		Key: "k", Label: "资兴东江镇", Kind: KindPlace, City: "资兴", Country: "CN",
		Anchors: []geo.Coordinate{{Latitude: 25.98, Longitude: 113.24}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if point.PlaceID != "town" || point.Precision == PrecisionUnresolved {
		t.Fatalf("point = %+v", point)
	}
}
