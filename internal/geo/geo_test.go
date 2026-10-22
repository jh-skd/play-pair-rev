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
