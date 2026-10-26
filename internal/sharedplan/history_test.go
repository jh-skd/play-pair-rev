package sharedplan

import (
	"errors"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func TestHistoryRejectsInvalidInput(t *testing.T) {
	for _, tt := range []struct {
		name, actor, trip string
		limit             int32
		before            int64
		want              error
	}{
		{name: "missing authentication", trip: "trip", limit: 20, want: fault.Unauthenticated},
		{name: "missing trip", actor: "member", limit: 20, want: fault.Invalid},
		{name: "zero limit", actor: "member", trip: "trip", want: fault.Invalid},
		{name: "negative limit", actor: "member", trip: "trip", limit: -1, want: fault.Invalid},
		{name: "limit above maximum", actor: "member", trip: "trip", limit: 51, want: fault.Invalid},
		{name: "negative cursor", actor: "member", trip: "trip", limit: 20, before: -1, want: fault.Invalid},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := New(nil).History(t.Context(), tt.actor, tt.trip, tt.limit, tt.before); !errors.Is(err, tt.want) {
				t.Fatalf("expected %v, got %v", tt.want, err)
			}
		})
	}
}
