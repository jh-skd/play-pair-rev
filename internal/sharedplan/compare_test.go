package sharedplan

import (
	"reflect"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

func TestCompareDraftsReportsStableNestedChanges(t *testing.T) {
	before := plan.Draft{
		Title:        "旧计划",
		Destinations: []string{"杭州"},
		Budget:       plan.Budget{Currency: "CNY", TotalMinor: 40000},
	}
	after := before
	after.Title = "新计划"
	after.Destinations = []string{"杭州", "绍兴"}
	after.Budget.TotalMinor = 45000

	got := CompareDrafts(before, after)
	want := []Difference{
		{Path: "/budget/total_minor", Change: Changed, Before: int64(40000), After: int64(45000)},
		{Path: "/destinations/1", Change: Added, After: "绍兴"},
		{Path: "/title", Change: Changed, Before: "旧计划", After: "新计划"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("differences = %#v; want %#v", got, want)
	}
}
