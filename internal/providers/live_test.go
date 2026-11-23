//go:build live

package providers

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/media"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
)

// This explicit, billable check never substitutes a stub or skips missing credentials.
func TestLiveProviders(t *testing.T) {
	key := os.Getenv("DEEPSEEK_API_KEY")
	if key == "" {
		t.Fatal("DEEPSEEK_API_KEY is required for live validation")
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	defer client.CloseIdleConnections()
	search := NewDeepSeekSearch(key, client)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	sources, err := search.Search(ctx, "杭州西湖风景区 官方 开放时间")
	if err != nil || len(sources) == 0 {
		t.Fatalf("live search failed: %v", err)
	}
	model, err := NewDeepSeek(key, client, search, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	output, err := model.Generate(ctx, planning.Input{Idea: "两人明年1月2日在杭州一日游，不住宿，预算400元。请先调用 search_web 查询西湖官方开放信息，再回复，并提供草稿。"})
	if err != nil {
		t.Fatal(err)
	}
	if output.Reply == "" || output.Draft == nil || len(output.Draft.Sources) == 0 {
		t.Fatal("live model did not complete the search and draft flow")
	}
}

func TestLiveWikimediaPlaceResolution(t *testing.T) {
	client := &http.Client{Timeout: 30 * time.Second}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	provider := NewWikimedia(client)
	for _, test := range []struct {
		text, local, city, country string
	}{
		{"白色恋人公园", "Shiroi Koibito Park", "札幌", "JP"},
		{"二条市场", "Nijo Market", "札幌", "JP"},
		{"广州塔", "Canton Tower", "广州", "CN"},
		{"清水寺", "Kiyomizu-dera", "京都", "JP"},
	} {
		images, err := provider.Search(ctx, media.Query{Text: test.text, LocalQuery: test.local, City: test.city, Country: test.country, Kind: media.KindPlace, Limit: 1})
		if err != nil || len(images) != 1 || !images[0].Verified || images[0].SourcePageURL == "" {
			t.Fatalf("live wikimedia %s: %+v %v", test.text, images, err)
		}
	}
}

func TestLivePhotonSearch(t *testing.T) {
	client := &http.Client{Timeout: 20 * time.Second}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	result, err := NewPhoton(client).Search(ctx, "大阪城", "大阪", "JP", 3)
	if err != nil || len(result) == 0 || result[0].CountryCode != "JP" {
		t.Fatalf("live photon search failed: %+v %v", result, err)
	}
}

func TestLiveAmapStaticMap(t *testing.T) {
	key := os.Getenv("AMAP_API_KEY")
	if key == "" {
		t.Fatal("AMAP_API_KEY is required for live validation")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	image, err := NewAmap(key, client).StaticMap(ctx, geo.MapRequest{
		Center: geo.Coordinate{Longitude: 120.15507, Latitude: 30.274085},
		Zoom:   13,
		Width:  640,
		Height: 360,
		Markers: []geo.MapMarker{{
			Coordinate: geo.Coordinate{Longitude: 120.15507, Latitude: 30.274085},
			Label:      "1",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(image.Data))
	if err != nil || config.Width != 640 || config.Height != 360 {
		t.Fatalf("PNG config = %+v, %v", config, err)
	}
}
