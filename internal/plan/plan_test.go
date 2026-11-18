package plan

import (
	"encoding/json"
	"os"
	"strings"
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
func TestPreferencesDoNotBlockDraft(t *testing.T) {
	d := example(t)
	cap := int64(1)
	d.Constraints.MaxBudgetMinor = &cap
	d.Constraints.LatestDate = "2020-01-01"
	d.Constraints.RequiredDestinations = []string{"东京"}
	if problems := d.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
}

func TestUnknownDetailsDoNotBlockDraft(t *testing.T) {
	d := example(t)
	d.Requirements = nil
	d.Unresolved = []string{"午餐餐厅待讨论"}
	d.LodgingNeeded = nil
	d.Lodging = nil
	d.Facts[0].Note = ""
	if problems := d.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
}

func TestNormalizeRecomputesBudgetFromItems(t *testing.T) {
	d := example(t)
	original := d.Budget.TotalMinor
	d.Budget.TotalMinor = 1
	d.Budget.Currency = " cny "
	d.Budget.Items = append(d.Budget.Items, Cost{Label: "  ", AmountMinor: 0}, Cost{Label: "", AmountMinor: 500})
	d.Normalize()
	if d.Budget.Currency != "CNY" || d.Budget.TotalMinor != original+500 {
		t.Fatalf("budget = %+v", d.Budget)
	}
	if len(d.Budget.Items) != 3 || d.Budget.Items[2].Label != "其他" {
		t.Fatalf("items = %+v", d.Budget.Items)
	}
	if problems := d.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
}

func TestNormalizeMovesSameDayPastEndToNextDay(t *testing.T) {
	for _, tc := range []struct{ start, end string }{
		{"2027-01-02T09:00:00+08:00", "2027-01-02T00:00:00+08:00"},
		{"2027-01-02T17:00:00+08:00", "2027-01-02T04:00:00+08:00"},
	} {
		start, err := time.Parse(time.RFC3339, tc.start)
		if err != nil {
			t.Fatal(err)
		}
		end, err := time.Parse(time.RFC3339, tc.end)
		if err != nil {
			t.Fatal(err)
		}
		d := example(t)
		d.EndDate = "2027-01-03"
		d.Activities = []Activity{{Start: start, End: end, Location: "夜间活动", Description: "跨午夜", Transport: "步行"}}
		d.Normalize()
		if !d.Activities[0].End.After(d.Activities[0].Start) {
			t.Fatalf("end = %s", d.Activities[0].End)
		}
		if problems := d.Problems(); len(problems) > 0 {
			t.Fatal(problems)
		}
	}
}

func TestNormalizeClipsOverlapsCreatedByRepair(t *testing.T) {
	d := example(t)
	d.Activities[1].Start = d.Activities[0].Start.Add(time.Hour)
	d.Normalize()
	if d.Activities[0].End.After(d.Activities[1].Start) {
		t.Fatalf("overlap remains: %s / %s", d.Activities[0].End, d.Activities[1].Start)
	}
	if problems := d.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
}

func TestNormalizeExpandsDatesForOvernightReturn(t *testing.T) {
	d := example(t)
	d.Timezone = "Pacific/Auckland"
	d.StartDate, d.EndDate = "2027-02-05", "2027-02-15"
	start, err := time.Parse(time.RFC3339, "2027-02-15T22:30:00+13:00")
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.Parse(time.RFC3339, "2027-02-16T06:30:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	d.Activities = []Activity{{
		Start: start, End: end, Location: "奥克兰 → 广州", Description: "返程航班", Transport: "航班",
	}}
	d.Normalize()
	if d.StartDate != "2027-02-05" || d.EndDate != "2027-02-16" {
		t.Fatalf("dates = %s..%s", d.StartDate, d.EndDate)
	}
	if problems := d.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
}

func TestNormalizeMarksUnsourcedFactsPending(t *testing.T) {
	d := example(t)
	d.Sources = []Source{{URL: "file:///secret", RetrievedAt: time.Now()}}
	d.Facts = []Fact{{Claim: "无法追溯的说法", SourceURLs: []string{"file:///secret", "https://missing.example"}}}
	d.Normalize()
	if len(d.Sources) != 0 || len(d.Facts[0].SourceURLs) != 0 || !d.Facts[0].Pending {
		t.Fatalf("sources=%+v facts=%+v", d.Sources, d.Facts)
	}
	if problems := d.Problems(); len(problems) > 0 {
		t.Fatal(problems)
	}
}

func TestNormalizeKeepsUnrepairableProblems(t *testing.T) {
	d := example(t)
	d.Budget.Items[0].AmountMinor = -1
	d.Activities[0].Transport = ""
	d.Normalize()
	problems := strings.Join(d.Problems(), "|")
	if !strings.Contains(problems, "budget item is invalid") || !strings.Contains(problems, "activities require") {
		t.Fatal(problems)
	}
}

func TestPlanContradictions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Draft)
	}{
		{"missing date", func(d *Draft) { d.StartDate = "" }},
		{"overlap", func(d *Draft) { d.Activities[1].Start = d.Activities[0].Start }},
		{"outside range", func(d *Draft) { d.Activities[1].End = d.Activities[1].End.Add(48 * time.Hour) }},
		{"missing transport", func(d *Draft) { d.Activities[0].Transport = "" }},
		{"budget mismatch", func(d *Draft) { d.Budget.TotalMinor++ }},
		{"negative budget", func(d *Draft) { d.Budget.Items[0].AmountMinor = -1 }},
		{"empty currency", func(d *Draft) { d.Budget.Currency = "" }},
		{"currency digits", func(d *Draft) { d.Budget.Currency = "123" }},
		{"duplicate assumptions", func(d *Draft) { d.Assumptions = append(d.Assumptions, d.Assumptions[0]) }},
		{"fabricated reference", func(d *Draft) { d.Facts[0].Pending = false; d.Facts[0].SourceURLs = []string{"https://fake.example"} }},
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
