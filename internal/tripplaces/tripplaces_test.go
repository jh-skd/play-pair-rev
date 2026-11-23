package tripplaces

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/placelookup"
)

type fakeRepo struct {
	places  map[string]Place
	upserts int
}

func newRepo() *fakeRepo { return &fakeRepo{places: map[string]Place{}} }

func (f *fakeRepo) ListTripPlaces(context.Context, string) ([]Place, error) {
	result := make([]Place, 0, len(f.places))
	for _, place := range f.places {
		result = append(result, place)
	}
	return result, nil
}

func (f *fakeRepo) GetTripPlace(_ context.Context, _, key string) (Place, error) {
	place, ok := f.places[key]
	if !ok {
		return Place{}, fault.NotFound
	}
	return place, nil
}

func (f *fakeRepo) UpsertTripPlace(_ context.Context, place Place) (Place, error) {
	f.upserts++
	if place.ResolvedAt.IsZero() {
		place.ResolvedAt = time.Now()
	}
	f.places[place.SubjectKey] = place
	return place, nil
}

type fakeResolver struct {
	point placelookup.Point
	err   error
	calls int
}

func (f *fakeResolver) Resolve(context.Context, placelookup.Subject) (placelookup.Point, error) {
	f.calls++
	return f.point, f.err
}

func TestResolvePersistsUnresolvedWithoutCoordinates(t *testing.T) {
	repo, resolver := newRepo(), &fakeResolver{point: placelookup.Point{Precision: placelookup.PrecisionUnresolved}}
	service := New(repo, resolver)
	place, err := service.Resolve(context.Background(), "user", "trip", Input{
		SubjectKey: "key-1", Label: "龙景峡谷", Kind: "place", Country: "CN", Fingerprint: "fp",
	})
	if err != nil {
		t.Fatal(err)
	}
	if place.Precision != "unresolved" || place.Latitude != nil {
		t.Fatalf("place = %+v", place)
	}
	if repo.upserts != 1 {
		t.Fatalf("upserts = %d", repo.upserts)
	}
}

func TestManualPinIsConfirmedAndNotOverwritten(t *testing.T) {
	repo, resolver := newRepo(), &fakeResolver{point: placelookup.Point{Precision: placelookup.PrecisionExact}}
	service := New(repo, resolver)
	inputs := Input{
		SubjectKey: "key-1", Label: "小东江观雾栈道", Kind: "place", Country: "CN", Fingerprint: "fp",
		Manual: &ManualPlace{
			ID: "manual:1", Name: "小东江观雾栈道", Address: "手动选点", Source: "manual", CountryCode: "CN",
			Coordinate: geo.Coordinate{Latitude: 25.9, Longitude: 113.2},
		},
	}
	place, err := service.Resolve(context.Background(), "user", "trip", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if place.ConfirmedBy != "user" || place.Precision != "exact" || place.Latitude == nil {
		t.Fatalf("place = %+v", place)
	}
	if _, err := service.Resolve(context.Background(), "other", "trip", Input{
		SubjectKey: "key-1", Label: "小东江观雾栈道", Kind: "place", Country: "CN", Fingerprint: "fp",
	}); err != nil {
		t.Fatal(err)
	}
	if resolver.calls != 0 {
		t.Fatalf("a confirmed pin must survive automatic retry; resolver calls = %d", resolver.calls)
	}
}

func TestProviderFailureIsNotPersisted(t *testing.T) {
	repo, resolver := newRepo(), &fakeResolver{err: fault.Unavailable}
	service := New(repo, resolver)
	_, err := service.Resolve(context.Background(), "user", "trip", Input{
		SubjectKey: "key-1", Label: "清晖园", Kind: "place", Country: "CN", Fingerprint: "fp",
	})
	if !errors.Is(err, fault.Unavailable) {
		t.Fatalf("error = %v", err)
	}
	if repo.upserts != 0 {
		t.Fatalf("a dependency failure must not pin an empty point")
	}
}

func TestValidationRejectsUnsafeKeys(t *testing.T) {
	service := New(newRepo(), &fakeResolver{})
	for _, input := range []Input{
		{SubjectKey: "../etc", Label: "x", Kind: "place"},
		{SubjectKey: "ok", Label: "", Kind: "place"},
		{SubjectKey: "ok", Label: "x", Kind: "unknown"},
		{SubjectKey: "ok", Label: "x", Kind: "place", Country: "CHN"},
	} {
		if _, err := service.Resolve(context.Background(), "user", "trip", input); !errors.Is(err, fault.Invalid) {
			t.Fatalf("%+v: %v", input, err)
		}
	}
}
