package providers

import (
	"context"
	"net/http"
	"strings"

	"github.com/Jason-skd/play-pair-rev/internal/places"
)

// AmapPlaces exposes Amap's China POI search through the global place
// interface. It is skipped outside China and when no Web Service key is set.
type AmapPlaces struct {
	amap *Amap
}

func NewAmapPlaces(key string, client *http.Client) places.Provider {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	return &AmapPlaces{amap: NewAmap(key, client)}
}

func (p *AmapPlaces) Search(ctx context.Context, query, city, country string, limit int) ([]places.Place, error) {
	if p == nil || p.amap == nil {
		return []places.Place{}, nil
	}
	if country = strings.ToUpper(strings.TrimSpace(country)); country != "" && country != "CN" {
		return []places.Place{}, nil
	}
	found, err := p.amap.Search(ctx, query, city)
	if err != nil {
		return nil, err
	}
	output := make([]places.Place, 0, len(found))
	for _, place := range found {
		output = append(output, places.Place{
			ID: place.ID, Name: place.Name, Address: place.Address,
			Coordinate: place.Coordinate, CountryCode: "CN", Source: place.Source,
		})
		if len(output) == limit {
			break
		}
	}
	return output, nil
}
