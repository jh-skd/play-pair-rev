package media

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type fakeProvider struct {
	images      []Image
	data        []byte
	contentType string
	fetches     int
	searches    int
	queries     []Query
	err         error
}

func (p *fakeProvider) Search(_ context.Context, query Query) ([]Image, error) {
	p.searches++
	p.queries = append(p.queries, query)
	return p.images, p.err
}

func (p *fakeProvider) Fetch(context.Context, string) ([]byte, string, error) {
	p.fetches++
	return p.data, p.contentType, nil
}

func TestSearchAssignsOpaquePathsAndCachesContent(t *testing.T) {
	provider := &fakeProvider{
		images:      []Image{{UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/1/", Source: "pixabay", MatchKind: MatchPixabaySearch}},
		data:        []byte("jpeg"),
		contentType: "image/jpeg",
	}
	service, err := New(provider)
	if err != nil {
		t.Fatal(err)
	}
	items, err := service.Search(context.Background(), Query{Text: "Tokyo", Kind: KindDestination, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ImagePath == "" || items[0].SourcePageURL == "" {
		t.Fatalf("unexpected candidates: %+v", items)
	}
	id := strings.TrimPrefix(items[0].ImagePath, "/media/images/")
	data, contentType, err := service.Content(context.Background(), id)
	if err != nil || string(data) != "jpeg" || contentType != "image/jpeg" {
		t.Fatalf("content: %q %q %v", data, contentType, err)
	}
	if _, _, err := service.Content(context.Background(), id); err != nil || provider.fetches != 1 {
		t.Fatalf("content should be cached: fetches=%d err=%v", provider.fetches, err)
	}
	if _, _, err := service.Content(context.Background(), "missing"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("missing handle: %v", err)
	}
}

func TestVerifiedDirectImageURLPassesThrough(t *testing.T) {
	provider := &fakeProvider{images: []Image{{
		DirectImageURL: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a.jpg/1200px-a.jpg",
		UpstreamURL:    "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a.jpg/1200px-a.jpg",
		SourcePageURL:  "https://commons.wikimedia.org/wiki/File:a.jpg",
		Source:         "wikimedia", MatchKind: MatchWikidataEntity, Verified: true, Title: "大通公園",
	}}}
	service, err := New(provider)
	if err != nil {
		t.Fatal(err)
	}
	items, err := service.Search(context.Background(), Query{Text: "大通公园", Kind: KindPlace, Limit: 1})
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v %v", items, err)
	}
	if items[0].ImagePath != provider.images[0].DirectImageURL {
		t.Fatalf("direct URL not used: %+v", items[0])
	}
}

func TestStockFallbackIsDestinationOnly(t *testing.T) {
	primary := &fakeProvider{images: []Image{{
		UpstreamURL:   "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a.jpg/1200px-a.jpg",
		SourcePageURL: "https://commons.wikimedia.org/wiki/File:a.jpg", Source: "wikimedia",
		Verified: true, Title: "札幌市",
	}}}
	stock := &fakeProvider{images: []Image{{
		UpstreamURL: "https://cdn.pixabay.com/sapporo.jpg", SourcePageURL: "https://pixabay.com/photos/sapporo-1/",
		Source: "pixabay", MatchKind: MatchPixabaySearch, Title: "sapporo, hokkaido, japan",
	}}}
	service, err := New(primary, stock)
	if err != nil {
		t.Fatal(err)
	}
	items, err := service.Search(context.Background(), Query{Text: "札幌", LocalQuery: "Sapporo", Kind: KindDestination, Limit: 1})
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v %v", items, err)
	}
	if items[0].Source != "pixabay" || stock.searches != 1 || primary.searches != 0 {
		t.Fatalf("destination should use matching stock: %+v stock=%d primary=%d", items[0], stock.searches, primary.searches)
	}

	items, err = service.Search(context.Background(), Query{Text: "白色恋人公园", LocalQuery: "Shiroi Koibito Park", Kind: KindPlace, Limit: 1})
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v %v", items, err)
	}
	if items[0].Source != "wikimedia" || primary.searches != 1 {
		t.Fatalf("place must use verified provider: %+v primary=%d", items[0], primary.searches)
	}
}

func TestStockImagesWithoutDestinationEvidenceAreDiscarded(t *testing.T) {
	primary := &fakeProvider{images: []Image{{UpstreamURL: "https://upload.wikimedia.org/a.jpg", SourcePageURL: "https://commons.wikimedia.org/wiki/File:a.jpg", Source: "wikimedia", Verified: true}}}
	stock := &fakeProvider{images: []Image{{UpstreamURL: "https://cdn.pixabay.com/b.jpg", SourcePageURL: "https://pixabay.com/photos/deer-1/", Source: "pixabay", Title: "deer, wildlife"}}}
	service, err := New(primary, stock)
	if err != nil {
		t.Fatal(err)
	}
	items, err := service.Search(context.Background(), Query{Text: "札幌", LocalQuery: "Sapporo", Kind: KindDestination, Limit: 1})
	if err != nil || len(items) != 1 || items[0].Source != "wikimedia" {
		t.Fatalf("unmatched stock should fall through to primary: %+v %v", items, err)
	}
}

func TestSearchCacheAvoidsRepeatedProviderCalls(t *testing.T) {
	provider := &fakeProvider{images: []Image{{UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/1/", Title: "Sapporo"}}}
	service, err := New(provider)
	if err != nil {
		t.Fatal(err)
	}
	query := Query{Text: "札幌", LocalQuery: "Sapporo", Kind: KindDestination, Limit: 1}
	if _, err := service.Search(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Search(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	if provider.searches != 1 {
		t.Fatalf("expected one provider search, got %d", provider.searches)
	}
}

func TestTransitAndLodgingSkipPhotos(t *testing.T) {
	provider := &fakeProvider{images: []Image{{UpstreamURL: "https://cdn.pixabay.com/a.jpg", SourcePageURL: "https://pixabay.com/photos/1/"}}}
	service, _ := New(provider)
	for _, kind := range []Kind{KindActivity, KindLodging} {
		items, err := service.Search(context.Background(), Query{Text: "上海浦东 → 东京成田", Kind: kind, Limit: 1})
		if err != nil || len(items) != 0 {
			t.Fatalf("%s: %+v %v", kind, items, err)
		}
	}
	if provider.searches != 0 {
		t.Fatalf("transit rows should not search images")
	}
}

func TestSearchValidation(t *testing.T) {
	service, err := New(&fakeProvider{})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []Query{
		{Text: "", Kind: KindPlace, Limit: 5},
		{Text: "   ", Kind: KindPlace, Limit: 5},
		{Text: "Tokyo", Kind: "unknown", Limit: 5},
		{Text: "Tokyo", Kind: KindPlace, Limit: 0},
		{Text: "Tokyo", Kind: KindPlace, Limit: 11},
		{Text: "Tokyo", Kind: KindPlace, Limit: 1, Country: "JPN"},
	} {
		if _, err := service.Search(context.Background(), test); !errors.Is(err, fault.Invalid) {
			t.Fatalf("%+v: %v", test, err)
		}
	}
}
