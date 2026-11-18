package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/media"
)

func wikimediaServer(t *testing.T, entities map[string]string, search map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/wikidata") && r.URL.Query().Get("action") == "wbsearchentities":
			key := r.URL.Query().Get("search") + "|" + r.URL.Query().Get("language")
			if value, ok := search[key]; ok {
				_, _ = w.Write([]byte(value))
				return
			}
			_, _ = w.Write([]byte(`{"search":[]}`))
		case strings.HasSuffix(r.URL.Path, "/wikidata") && r.URL.Query().Get("action") == "wbgetentities":
			ids := strings.Split(r.URL.Query().Get("ids"), "|")
			parts := make([]string, 0, len(ids))
			for _, id := range ids {
				if value, ok := entities[id]; ok {
					parts = append(parts, `"`+id+`":`+value)
				}
			}
			_, _ = w.Write([]byte(`{"entities":{` + strings.Join(parts, ",") + `}}`))
		case strings.HasSuffix(r.URL.Path, "/commons"):
			_, _ = w.Write([]byte(`{"query":{"pages":[{"title":"File:Shiroi Koibito Park.jpg","imageinfo":[{"thumburl":"https://upload.wikimedia.org/wikipedia/commons/thumb/a/a.jpg/1200px-a.jpg","url":"https://upload.wikimedia.org/wikipedia/commons/a/a.jpg","descriptionurl":"https://commons.wikimedia.org/wiki/File:Shiroi_Koibito_Park.jpg","mime":"image/jpeg","width":1200,"height":800,"extmetadata":{"CommonsMetadataExtension":{"value":1.2},"Artist":{"value":"Photographer"},"LicenseShortName":{"value":"CC BY-SA 4.0"},"LicenseUrl":{"value":"https://creativecommons.org/licenses/by-sa/4.0/"}}}]}]}}`))
		default:
			t.Fatalf("unexpected request: %s", r.URL.String())
		}
	}))
}

func wikimediaProvider(t *testing.T, server *httptest.Server) *Wikimedia {
	t.Helper()
	provider := NewWikimedia(server.Client())
	provider.wikidata = server.URL + "/wikidata"
	provider.commons = server.URL + "/commons"
	provider.wikipedia["zh"] = server.URL + "/wikipedia-zh"
	provider.wikipedia["ja"] = server.URL + "/wikipedia-ja"
	provider.wikipedia["en"] = server.URL + "/wikipedia-en"
	return provider
}

func TestWikimediaResolvesSpecificPlaceEntity(t *testing.T) {
	entity := `{"id":"Q56963453","labels":{"ja":{"language":"ja","value":"白い恋人パーク"},"en":{"language":"en","value":"SHIROI KOIBITO PARK"}},"aliases":{},"descriptions":{"en":{"language":"en","value":"building in Sapporo, Japan"}},"claims":{"P18":[{"mainsnak":{"datavalue":{"value":"Shiroi Koibito Park.jpg","type":"string"}}}],"P625":[{"mainsnak":{"datavalue":{"value":{"latitude":43.0886,"longitude":141.2717},"type":"globecoordinate"}}}]},"sitelinks":{"jawiki":{"title":"白い恋人パーク"}}}`
	search := map[string]string{
		"Shiroi Koibito Park|en": `{"search":[{"id":"Q56963453","label":"SHIROI KOIBITO PARK","description":"building in Sapporo, Japan","match":{"type":"label"}}]}`,
	}
	server := wikimediaServer(t, map[string]string{"Q56963453": entity}, search)
	defer server.Close()
	provider := wikimediaProvider(t, server)

	images, err := provider.Search(context.Background(), media.Query{
		Text: "白色恋人公园", LocalQuery: "Shiroi Koibito Park", City: "札幌", Country: "JP", Kind: media.KindPlace, Limit: 1,
	})
	if err != nil || len(images) != 1 {
		t.Fatalf("%+v %v", images, err)
	}
	image := images[0]
	if !image.Verified || image.MatchKind != media.MatchWikidataEntity || image.Title != "白い恋人パーク" {
		t.Fatalf("unexpected image: %+v", image)
	}
	if image.DirectImageURL != "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a.jpg/1200px-a.jpg" {
		t.Fatalf("direct URL: %s", image.DirectImageURL)
	}
	if image.SourcePageURL != "https://commons.wikimedia.org/wiki/File:Shiroi_Koibito_Park.jpg" || image.Author != "Photographer" {
		t.Fatalf("attribution: %+v", image)
	}
}

func TestWikimediaUsesHasPartForParkSuffix(t *testing.T) {
	brand := `{"id":"Q5360985","labels":{"zh":{"language":"zh","value":"白色恋人"}},"aliases":{},"descriptions":{"en":{"language":"en","value":"Japanese cookie"}},"claims":{"P18":[{"mainsnak":{"datavalue":{"value":"Shiroi koibito.jpg","type":"string"}}}],"P527":[{"mainsnak":{"datavalue":{"value":{"id":"Q56963453"},"type":"wikibase-entityid"}}}]},"sitelinks":{}}`
	park := `{"id":"Q56963453","labels":{"ja":{"language":"ja","value":"白い恋人パーク"}},"aliases":{},"descriptions":{"en":{"language":"en","value":"building in Sapporo, Japan"}},"claims":{"P18":[{"mainsnak":{"datavalue":{"value":"Shiroi Koibito Park.jpg","type":"string"}}}],"P625":[{"mainsnak":{"datavalue":{"value":{"latitude":43.0886,"longitude":141.2717},"type":"globecoordinate"}}}]},"sitelinks":{"jawiki":{"title":"白い恋人パーク"}}}`
	search := map[string]string{
		"白色恋人|zh": `{"search":[{"id":"Q5360985","label":"白色恋人","description":"Japanese cookie","match":{"type":"label"}}]}`,
	}
	server := wikimediaServer(t, map[string]string{"Q5360985": brand, "Q56963453": park}, search)
	defer server.Close()
	provider := wikimediaProvider(t, server)

	images, err := provider.Search(context.Background(), media.Query{Text: "白色恋人公园", City: "札幌", Kind: media.KindPlace, Limit: 1})
	if err != nil || len(images) != 1 {
		t.Fatalf("%+v %v", images, err)
	}
	if images[0].Title != "白い恋人パーク" || !images[0].Verified {
		t.Fatalf("expected the park part, got %+v", images[0])
	}
}

func TestWikimediaKeepsBestAliasVariantOfSameEntity(t *testing.T) {
	entity := `{"id":"Q11371661","labels":{"ja":{"language":"ja","value":"二条市場"},"en":{"language":"en","value":"Nijō fish market"}},"aliases":{},"descriptions":{},"claims":{"P625":[{"mainsnak":{"datavalue":{"value":{"latitude":43.06,"longitude":141.35},"type":"globecoordinate"}}}]},"sitelinks":{}}`
	search := map[string]string{
		"Nijo Market|en": `{"search":[{"id":"Q11371661","label":"Nijō fish market","match":{"type":"label"}},{"id":"Q11371661","label":"二条市場","match":{"type":"alias"}}]}`,
	}
	server := wikimediaServer(t, map[string]string{"Q11371661": entity}, search)
	defer server.Close()
	provider := wikimediaProvider(t, server)

	found, ok, err := provider.resolveEntity(context.Background(), media.Query{
		Text: "二条市场", LocalQuery: "Nijo Market", City: "札幌", Country: "JP", Kind: media.KindPlace, Limit: 1,
	})
	if err != nil || !ok || found.ID != "Q11371661" {
		t.Fatalf("ok=%v id=%s err=%v", ok, found.ID, err)
	}
}

func TestWikimediaRejectsUnmatchedPlace(t *testing.T) {
	server := wikimediaServer(t, map[string]string{}, map[string]string{})
	defer server.Close()
	provider := wikimediaProvider(t, server)

	images, err := provider.Search(context.Background(), media.Query{Text: "二条市场", City: "札幌", Kind: media.KindPlace, Limit: 1})
	if err != nil || len(images) != 0 {
		t.Fatalf("unexpected place match: %+v %v", images, err)
	}
}

func TestWikimediaRejectsFlagImage(t *testing.T) {
	entity := `{"id":"Q17","labels":{"zh":{"language":"zh","value":"日本"}},"aliases":{},"descriptions":{},"claims":{"P18":[{"mainsnak":{"datavalue":{"value":"Flag of Japan.svg","type":"string"}}}]},"sitelinks":{}}`
	search := map[string]string{"日本|zh": `{"search":[{"id":"Q17","label":"日本","description":"country in East Asia","match":{"type":"label"}}]}`}
	server := wikimediaServer(t, map[string]string{"Q17": entity}, search)
	defer server.Close()
	provider := wikimediaProvider(t, server)

	images, err := provider.Search(context.Background(), media.Query{Text: "日本", Kind: media.KindDestination, Limit: 1})
	if err != nil || len(images) != 0 {
		t.Fatalf("flag should not be used as a destination cover: %+v %v", images, err)
	}
}
