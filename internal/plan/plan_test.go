package plan

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func example(t *testing.T) Draft {
	t.Helper()
	data, err := os.ReadFile("testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var d Draft
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	return d
}
func TestExecutablePlan(t *testing.T) {
	if problems := example(t).Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
}
func TestPlanContradictions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Draft)
	}{
		{"missing date", func(d *Draft) { d.StartDate = "" }},
		{"hard budget", func(d *Draft) { cap := int64(39999); d.Constraints.MaxBudgetMinor = &cap }},
		{"hard availability", func(d *Draft) { d.Constraints.LatestDate = "2027-01-01" }},
		{"hard destination", func(d *Draft) { d.Constraints.RequiredDestinations = []string{"东京"} }},
		{"unresolved contradiction", func(d *Draft) { d.Unresolved = []string{"用户预算与交通费用冲突"} }},
		{"overlap", func(d *Draft) { d.Activities[1].Start = d.Activities[0].Start }},
		{"outside range", func(d *Draft) { d.Activities[1].End = d.Activities[1].End.Add(48 * time.Hour) }},
		{"missing transport", func(d *Draft) { d.Activities[0].Transport = "" }},
		{"budget mismatch", func(d *Draft) { d.Budget.TotalMinor++ }},
		{"negative budget", func(d *Draft) { d.Budget.Items[0].AmountMinor = -1 }},
		{"empty currency", func(d *Draft) { d.Budget.Currency = "" }},
		{"currency digits", func(d *Draft) { d.Budget.Currency = "123" }},
		{"missing overnight", func(d *Draft) { d.EndDate = "2027-01-03"; yes := true; d.LodgingNeeded = &yes }},
		{"missing lodging decision", func(d *Draft) { d.LodgingNeeded = nil }},
		{"duplicate assumptions", func(d *Draft) { d.Assumptions = append(d.Assumptions, d.Assumptions[0]) }},
		{"fabricated reference", func(d *Draft) { d.Facts[0].Pending = false; d.Facts[0].SourceURLs = []string{"https://fake.example"} }},
		{"unexplained pending", func(d *Draft) { d.Facts[0].Note = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := example(t)
			tc.change(&d)
			if len(d.Problems()) == 0 {
				t.Fatal("contradiction accepted")
			}
		})
	}
}
