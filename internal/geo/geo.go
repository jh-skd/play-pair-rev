// Package geo provides location lookup and walking directions without changing plans.
package geo

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type Coordinate struct {
	Longitude float64 `json:"longitude"`
	Latitude  float64 `json:"latitude"`
}

func (point Coordinate) Valid() bool {
	return !math.IsNaN(point.Longitude) && !math.IsInf(point.Longitude, 0) &&
		!math.IsNaN(point.Latitude) && !math.IsInf(point.Latitude, 0) &&
		point.Longitude >= 73 && point.Longitude <= 135 && point.Latitude >= 18 && point.Latitude <= 54
}

// ValidGlobal accepts any point on Earth. The China bounds in Valid belong to the
// Amap route and static-map surface and must not filter worldwide place lookup.
func (point Coordinate) ValidGlobal() bool {
	return !math.IsNaN(point.Longitude) && !math.IsInf(point.Longitude, 0) &&
		!math.IsNaN(point.Latitude) && !math.IsInf(point.Latitude, 0) &&
		point.Longitude >= -180 && point.Longitude <= 180 && point.Latitude >= -90 && point.Latitude <= 90
}

type Place struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Address    string     `json:"address"`
	Coordinate Coordinate `json:"coordinate"`
	Source     string     `json:"source"`
}

type Route struct {
	Origin          Coordinate `json:"origin"`
	Destination     Coordinate `json:"destination"`
	Mode            string     `json:"mode"`
	DistanceMeters  int        `json:"distance_meters"`
	DurationSeconds int        `json:"duration_seconds"`
	Source          string     `json:"source"`
}

type MapMarker struct {
	Coordinate Coordinate
	Label      string
}

type MapRequest struct {
	Center  Coordinate
	Zoom    int
	Width   int
	Height  int
	Markers []MapMarker
}

type MapImage struct {
	Data []byte
}

func validMapLabel(label string) bool {
	if label == "" {
		return true
	}
	r, size := utf8.DecodeRuneInString(label)
	return size == len(label) &&
		((r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= '\u4e00' && r <= '\u9fff'))
}

func (request MapRequest) Valid() bool {
	if !request.Center.Valid() ||
		request.Zoom < 1 || request.Zoom > 17 ||
		request.Width < 320 || request.Width > 1024 ||
		request.Height < 320 || request.Height > 1024 ||
		request.Width > request.Height*3 || request.Height > request.Width*3 ||
		len(request.Markers) > 10 {
		return false
	}
	for _, marker := range request.Markers {
		if !marker.Coordinate.Valid() || !validMapLabel(marker.Label) {
			return false
		}
	}
	return true
}

type Provider interface {
	Search(context.Context, string, string) ([]Place, error)
	Place(context.Context, string) (Place, error)
	Walk(context.Context, Coordinate, Coordinate) (Route, error)
	StaticMap(context.Context, MapRequest) (MapImage, error)
}

type Service struct{ provider Provider }

func New(provider Provider) *Service { return &Service{provider: provider} }

func (service *Service) Search(ctx context.Context, query, city string) ([]Place, error) {
	query, city = strings.TrimSpace(query), strings.TrimSpace(city)
	if query == "" || city == "" || utf8.RuneCountInString(query) > 80 || utf8.RuneCountInString(city) > 40 {
		return nil, fault.Invalid
	}
	if service.provider == nil {
		return nil, fault.Unavailable
	}
	return service.provider.Search(ctx, query, city)
}

func (service *Service) Place(ctx context.Context, id string) (Place, error) {
	id = strings.TrimSpace(id)
	if id == "" || utf8.RuneCountInString(id) > 128 {
		return Place{}, fault.Invalid
	}
	if service.provider == nil {
		return Place{}, fault.Unavailable
	}
	return service.provider.Place(ctx, id)
}

func (service *Service) Walk(ctx context.Context, origin, destination Coordinate) (Route, error) {
	if !origin.Valid() || !destination.Valid() || origin == destination {
		return Route{}, fault.Invalid
	}
	if service.provider == nil {
		return Route{}, fault.Unavailable
	}
	return service.provider.Walk(ctx, origin, destination)
}

func (service *Service) StaticMap(ctx context.Context, request MapRequest) (MapImage, error) {
	if !request.Valid() {
		return MapImage{}, fault.Invalid
	}
	if service.provider == nil {
		return MapImage{}, fault.Unavailable
	}
	return service.provider.StaticMap(ctx, request)
}
