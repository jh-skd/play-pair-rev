package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/placelookup"
	"github.com/Jason-skd/play-pair-rev/internal/places"
	"github.com/Jason-skd/play-pair-rev/internal/providers"
)

func main() {
	client := &http.Client{Timeout: 20 * time.Second}
	defer client.CloseIdleConnections()
	chain, err := places.New(
		providers.NewOpenMeteoGeocoder(client),
		providers.NewAmapPlaces(os.Getenv("AMAP_API_KEY"), client),
		providers.NewPhoton(client),
		providers.NewWikipediaPlaces(client),
	)
	if err != nil {
		panic(err)
	}
	chain.SetTranslator(providers.NewMyMemoryTranslator(client))
	resolver := placelookup.New(chain, providers.NewMyMemoryTranslator(client))
	resolver.SetFallbacks(providers.NewWikipediaPlaces(client), providers.NewNominatim(client))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cases := []placelookup.Subject{
		{Key: "1", Label: "佛山站", Kind: placelookup.KindTransit, City: "佛山", Country: "CN", Anchors: []geo.Coordinate{{Latitude: 23.02, Longitude: 113.12}}},
		{Key: "2", Label: "郴州西站", Kind: placelookup.KindTransit, City: "郴州", Country: "CN", Anchors: []geo.Coordinate{{Latitude: 25.77, Longitude: 113.02}}},
		{Key: "3", Label: "资兴东江镇", Kind: placelookup.KindPlace, City: "郴州", Country: "CN", Destinations: []string{"郴州", "高椅岭", "资兴（东江湖·小东江）"}, Anchors: []geo.Coordinate{{Latitude: 25.98, Longitude: 113.24}}},
		{Key: "4", Label: "小东江观雾栈道", Kind: placelookup.KindPlace, City: "资兴", Country: "CN", Destinations: []string{"郴州", "高椅岭", "资兴（东江湖·小东江）"}, Anchors: []geo.Coordinate{{Latitude: 25.98, Longitude: 113.24}}},
		{Key: "5", Label: "龙景峡谷", Kind: placelookup.KindPlace, City: "资兴", Country: "CN", Destinations: []string{"郴州", "高椅岭", "资兴（东江湖·小东江）"}, Anchors: []geo.Coordinate{{Latitude: 25.98, Longitude: 113.24}}},
		{Key: "6", Label: "清晖园", Kind: placelookup.KindPlace, City: "佛山顺德大良", Country: "CN", Anchors: []geo.Coordinate{{Latitude: 22.84, Longitude: 113.25}}},
		{Key: "7", Label: "逢简水乡", Kind: placelookup.KindPlace, City: "佛山顺德杏坛逢简水乡", Country: "CN", Anchors: []geo.Coordinate{{Latitude: 22.82, Longitude: 113.15}}},
		{Key: "8", Label: "白色恋人公园", Kind: placelookup.KindPlace, City: "札幌", Country: "JP", Anchors: []geo.Coordinate{{Latitude: 43.06, Longitude: 141.35}}},
		{Key: "9", Label: "登别地狱谷", Kind: placelookup.KindPlace, City: "登别", Country: "JP", Anchors: []geo.Coordinate{{Latitude: 42.49, Longitude: 141.15}}},
		{Key: "10", Label: "岚山", Kind: placelookup.KindPlace, City: "京都", Country: "JP", Anchors: []geo.Coordinate{{Latitude: 35.01, Longitude: 135.68}}},
		{Key: "11", Label: "埃菲尔铁塔", Kind: placelookup.KindPlace, City: "巴黎", Country: "FR", Anchors: []geo.Coordinate{{Latitude: 48.86, Longitude: 2.35}}},
		{Key: "12", Label: "大英博物馆", Kind: placelookup.KindPlace, City: "伦敦", Country: "GB", Destinations: []string{"伦敦", "爱丁堡"}, Anchors: []geo.Coordinate{{Latitude: 51.5074, Longitude: -0.1278}}},
		{Key: "13", Label: "爱丁堡城堡", Kind: placelookup.KindPlace, City: "爱丁堡", Country: "GB", Destinations: []string{"伦敦", "爱丁堡"}, Anchors: []geo.Coordinate{{Latitude: 55.9533, Longitude: -3.1883}}},
		{Key: "14", Label: "伦敦国王十字车站", Kind: placelookup.KindTransit, City: "伦敦", Country: "GB", Destinations: []string{"伦敦", "爱丁堡"}, Anchors: []geo.Coordinate{{Latitude: 51.5074, Longitude: -0.1278}}},
		{Key: "15", Label: "博罗市场", Kind: placelookup.KindPlace, City: "伦敦", Country: "GB", Destinations: []string{"伦敦", "爱丁堡"}, Anchors: []geo.Coordinate{{Latitude: 51.5074, Longitude: -0.1278}}},
	}
	filter := strings.TrimSpace(os.Getenv("PLACE_CASE"))
	for _, subject := range cases {
		if filter != "" && !strings.Contains(subject.Label, filter) {
			continue
		}
		start := time.Now()
		point, err := resolver.Resolve(ctx, subject)
		fmt.Printf("%-14s city=%-12s -> precision=%-10s %-28s %s (%dms) err=%v\n",
			subject.Label, subject.City, point.Precision, point.Name, coordinate(point), time.Since(start).Milliseconds(), err)
	}

	key := strings.TrimSpace(os.Getenv("AMAP_API_KEY"))
	if key == "" {
		fmt.Println("\nAmap: AMAP_API_KEY is empty; POI accuracy cannot be validated live.")
		return
	}
	fmt.Println("\nAmap POI search:")
	amap := providers.NewAmap(key, client)
	for _, subject := range cases {
		found, err := amap.Search(ctx, subject.Label, subject.City)
		fmt.Printf("  %-14s city=%-12s -> %d result(s) err=%v\n", subject.Label, subject.City, len(found), err)
		for _, place := range found {
			if strings.TrimSpace(place.Name) == "" {
				continue
			}
			fmt.Printf("    %s | %s | %.5f,%.5f\n", place.Name, place.Address, place.Coordinate.Latitude, place.Coordinate.Longitude)
			break
		}
	}
}

func coordinate(point placelookup.Point) string {
	if point.Coordinate == nil {
		return "-"
	}
	return fmt.Sprintf("%.5f,%.5f %s", point.Coordinate.Latitude, point.Coordinate.Longitude, point.Address)
}
