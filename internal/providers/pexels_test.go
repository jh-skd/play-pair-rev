package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/media"
)

func TestPexelsSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" || r.URL.Query().Get("query") != "Tokyo" {
			t.Fatalf("unexpected request: %s", r.URL.String())
		}
		if r.Header.Get("Authorization") != "test-key" {
			t.Fatalf("missing authorization")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"photos":[{"id":1,"width":1200,"height":800,"url":"https://www.pexels.com/photo/1/","photographer":"A Photographer","alt":"Tokyo skyline","src":{"large2x":"https://images.pexels.com/1.jpg","large":"https://images.pexels.com/1-large.jpg"}}]}`))
	}))
	defer server.Close()
	provider := NewPexels("test-key", server.Client())
	provider.endpoint = server.URL

	images, err := provider.Search(context.Background(), media.Query{Text: "Tokyo", Kind: media.KindDestination, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 {
		t.Fatalf("images: %+v", images)
	}
	image := images[0]
	if image.UpstreamURL != "https://images.pexels.com/1.jpg" || image.SourcePageURL != "https://www.pexels.com/photo/1/" || image.Author != "A Photographer" || image.License != "Pexels License" || image.MatchKind != media.MatchPexelsSearch {
		t.Fatalf("unexpected image: %+v", image)
	}
}

func TestPexelsSearchFailures(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		provider := NewPexels("test-key", server.Client())
		provider.endpoint = server.URL
		_, err := provider.Search(context.Background(), media.Query{Text: "Tokyo", Kind: media.KindDestination, Limit: 5})
		if status == http.StatusTooManyRequests {
			if err != fault.RateLimited {
				t.Fatalf("status %d: %v", status, err)
			}
		} else if err != fault.Unavailable {
			t.Fatalf("status %d: %v", status, err)
		}
		server.Close()
	}
	if _, err := NewPexels("", nil).Search(context.Background(), media.Query{Text: "Tokyo", Kind: media.KindDestination, Limit: 5}); err != fault.Unavailable {
		t.Fatalf("missing key: %v", err)
	}
}
