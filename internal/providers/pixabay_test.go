package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/media"
)

func TestPixabaySearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "test-key" || r.URL.Query().Get("q") != "Tokyo Tower" || r.URL.Query().Get("per_page") != "3" {
			t.Fatalf("unexpected query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hits":[{"id":1,"pageURL":"https://pixabay.com/photos/1/","tags":"tokyo, tower","largeImageURL":"https://cdn.pixabay.com/photo/1.jpg","imageWidth":1200,"imageHeight":800,"user":"Photographer"}]}`))
	}))
	defer server.Close()
	provider := NewPixabay("test-key", server.Client())
	provider.endpoint = server.URL

	images, err := provider.Search(context.Background(), media.Query{Text: "Tokyo Tower", Kind: media.KindDestination, Limit: 1})
	if err != nil || len(images) != 1 {
		t.Fatalf("%+v %v", images, err)
	}
	image := images[0]
	if image.UpstreamURL != "https://cdn.pixabay.com/photo/1.jpg" || image.SourcePageURL != "https://pixabay.com/photos/1/" || image.Author != "Photographer" || image.Source != "pixabay" || image.MatchKind != media.MatchPixabaySearch {
		t.Fatalf("unexpected image: %+v", image)
	}
}

func TestPixabayFailures(t *testing.T) {
	if _, err := NewPixabay("", nil).Search(context.Background(), media.Query{Text: "Tokyo", Kind: media.KindDestination, Limit: 3}); err != fault.Unavailable {
		t.Fatalf("missing key: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer server.Close()
	provider := NewPixabay("test-key", server.Client())
	provider.endpoint = server.URL
	if _, err := provider.Search(context.Background(), media.Query{Text: "Tokyo", Kind: media.KindDestination, Limit: 3}); err != fault.RateLimited {
		t.Fatalf("rate limit: %v", err)
	}
}
