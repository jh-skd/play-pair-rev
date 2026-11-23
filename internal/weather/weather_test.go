package weather

import (
	"context"
	"errors"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type fakeProvider struct {
	value Forecast
	calls int
}

func (f *fakeProvider) Forecast(context.Context, string, int) (Forecast, error) {
	f.calls++
	return f.value, nil
}

func (f *fakeProvider) History(context.Context, string, string, string) (Forecast, error) {
	return f.value, nil
}

func TestForecastValidatesAndCaches(t *testing.T) {
	provider := &fakeProvider{value: Forecast{Location: "东京", Days: []Day{{Date: "2026-12-01"}, {Date: "2026-12-02"}, {Date: "2026-12-03"}}}}
	service, err := New(provider)
	if err != nil {
		t.Fatal(err)
	}
	value, err := service.Forecast(context.Background(), "东京", 2)
	if err != nil || len(value.Days) != 2 {
		t.Fatalf("%+v %v", value, err)
	}
	if _, err := service.Forecast(context.Background(), "东京", 2); err != nil || provider.calls != 1 {
		t.Fatalf("cache: calls=%d err=%v", provider.calls, err)
	}
	for _, tc := range []struct {
		query string
		days  int
	}{{"", 3}, {"东京", 0}, {"东京", 11}} {
		if _, err := service.Forecast(context.Background(), tc.query, tc.days); !errors.Is(err, fault.Invalid) {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
