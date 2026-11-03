package geo

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func TestValidationBeforeProvider(t *testing.T) {
	service := New(nil)
	for _, input := range [][2]string{{"", "??"}, {"??", ""}} {
		if _, err := service.Search(context.Background(), input[0], input[1]); !errors.Is(err, fault.Invalid) {
			t.Fatalf("search %v: %v", input, err)
		}
	}
	for _, point := range []Coordinate{{Longitude: math.NaN(), Latitude: 30}, {Longitude: 135.8, Latitude: 35}, {Longitude: 120, Latitude: 90}} {
		if _, err := service.Walk(context.Background(), point, Coordinate{Longitude: 120, Latitude: 30}); !errors.Is(err, fault.Invalid) {
			t.Fatalf("point %+v: %v", point, err)
		}
	}
	if _, err := service.Search(context.Background(), "??", "??"); !errors.Is(err, fault.Unavailable) {
		t.Fatal(err)
	}
}

func TestStaticMapRejectsInvalidViewport(t *testing.T) {
	valid := MapRequest{
		Center: Coordinate{Longitude: 120.1, Latitude: 30.2},
		Zoom:   13,
		Width:  640,
		Height: 360,
		Markers: []MapMarker{{
			Coordinate: Coordinate{Longitude: 120.2, Latitude: 30.3},
			Label:      "1",
		}},
	}
	service := New(nil)
	for name, mutate := range map[string]func(*MapRequest){
		"center": func(request *MapRequest) {
			request.Center = Coordinate{Longitude: 120, Latitude: 90}
		},
		"zoom low":   func(request *MapRequest) { request.Zoom = 0 },
		"zoom high":  func(request *MapRequest) { request.Zoom = 18 },
		"width low":  func(request *MapRequest) { request.Width = 319 },
		"width high": func(request *MapRequest) { request.Width = 1025 },
		"height low": func(request *MapRequest) { request.Height = 319 },
		"aspect ratio": func(request *MapRequest) {
			request.Width, request.Height = 1024, 320
		},
		"marker coordinate": func(request *MapRequest) {
			request.Markers[0].Coordinate = Coordinate{Longitude: 120, Latitude: 0}
		},
		"marker label": func(request *MapRequest) { request.Markers[0].Label = "12" },
		"blank label":  func(request *MapRequest) { request.Markers[0].Label = " " },
		"delimiter label": func(request *MapRequest) {
			request.Markers[0].Label = "|"
		},
		"too many markers": func(request *MapRequest) {
			request.Markers = make([]MapMarker, 11)
			for i := range request.Markers {
				request.Markers[i] = valid.Markers[0]
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			request := valid
			request.Markers = append([]MapMarker(nil), valid.Markers...)
			mutate(&request)
			if _, err := service.StaticMap(context.Background(), request); !errors.Is(err, fault.Invalid) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	if _, err := service.StaticMap(context.Background(), valid); !errors.Is(err, fault.Unavailable) {
		t.Fatalf("valid request without provider = %v", err)
	}
}
