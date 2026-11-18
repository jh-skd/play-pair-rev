package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWikipediaPlacesUsesArticleCoordinates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zh/api.php" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("gsrsearch") == "" {
			t.Fatal("missing search")
		}
		_, _ = w.Write([]byte(`{"query":{"pages":{
			"1":{"pageid":1,"title":"大英博物馆","coordinates":[{"lat":51.5194,"lon":-0.1269}]},
			"2":{"pageid":2,"title":"博物馆","coordinates":[{"lat":1,"lon":1}]}
		}}}`))
	}))
	defer server.Close()
	provider := NewWikipediaPlaces(server.Client())
	provider.wiki = server.URL + "/%s/api.php"
	provider.wd = server.URL + "/wd"
	result, err := provider.Search(context.Background(), "大英博物馆", "伦敦", "GB", 3)
	if err != nil || len(result) != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if result[0].Name != "大英博物馆" || result[0].Coordinate.Latitude != 51.5194 || result[0].CountryCode != "GB" {
		t.Fatalf("place = %+v", result[0])
	}
}

func TestWikipediaPlacesFallsBackToWikidataCoordinates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/zh/api.php":
			_, _ = w.Write([]byte(`{"query":{"pages":{
				"1":{"pageid":1,"title":"苏格兰国家博物馆","pageprops":{"wikibase_item":"Q1633842"}}
			}}}`))
		case "/wd":
			_, _ = w.Write([]byte(`{"entities":{"Q1633842":{"claims":{"P625":[{"mainsnak":{"datavalue":{"value":{"latitude":55.9469,"longitude":-3.19}}}}]}}}}`))
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	defer server.Close()
	provider := NewWikipediaPlaces(server.Client())
	provider.wiki = server.URL + "/%s/api.php"
	provider.wd = server.URL + "/wd"
	result, err := provider.Search(context.Background(), "苏格兰国家博物馆", "爱丁堡", "GB", 3)
	if err != nil || len(result) != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if result[0].Coordinate.Latitude != 55.9469 {
		t.Fatalf("place = %+v", result[0])
	}
}

func TestWikipediaPlacesDropsUnrelatedArticles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"query":{"pages":{
			"1":{"pageid":1,"title":"圣卡斯伯特教堂","coordinates":[{"lat":55.9496,"lon":-3.2052}]}
		}}}`))
	}))
	defer server.Close()
	provider := NewWikipediaPlaces(server.Client())
	provider.wiki = server.URL + "/%s/api.php"
	provider.wd = server.URL + "/wd"
	result, err := provider.Search(context.Background(), "草市街", "爱丁堡", "GB", 3)
	if err != nil || len(result) != 0 {
		t.Fatalf("result = %+v, %v", result, err)
	}
}
