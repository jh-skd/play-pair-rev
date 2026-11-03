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
