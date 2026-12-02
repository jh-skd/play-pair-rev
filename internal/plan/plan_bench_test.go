package plan

import (
	"fmt"
	"testing"
	"time"
)

type benchPlanSize struct {
	name       string
	days       int
	activities int
}

var benchPlanSizes = []benchPlanSize{
	{name: "Small_3d_8a", days: 3, activities: 8},
	{name: "Medium_7d_25a", days: 7, activities: 25},
	{name: "Large_21d_80a", days: 21, activities: 80},
}

func makeBenchmarkDraft(days, activityCount int) Draft {
	loc := time.FixedZone("CST", 8*3600)
	startDay := time.Date(2027, 4, 1, 0, 0, 0, 0, loc)
	endDay := startDay.AddDate(0, 0, days-1)

	activities := make([]Activity, 0, activityCount)
	for i := 0; i < activityCount; i++ {
		dayIdx := (i * days) / activityCount
		slotInDay := i - (dayIdx*activityCount+days-1)/days
		if slotInDay < 0 {
			slotInDay = 0
		}
		// Ensure strictly increasing non-overlapping slots within each day.
		dayStart := startDay.AddDate(0, 0, dayIdx)
		var prevSameDay int
		for j := len(activities) - 1; j >= 0; j-- {
			if activities[j].Start.Format(time.DateOnly) == dayStart.Format(time.DateOnly) {
				prevSameDay++
			} else {
				break
			}
		}
		beginHour := 8 + prevSameDay*2
		start := time.Date(dayStart.Year(), dayStart.Month(), dayStart.Day(), beginHour, 30, 0, 0, loc)
		end := start.Add(90 * time.Minute)
		activities = append(activities, Activity{
			Start:       start,
			End:         end,
			Location:    fmt.Sprintf("景点-%02d", i+1),
			Description: fmt.Sprintf("第%d天行程安排%d：参观与步行游览", dayIdx+1, prevSameDay+1),
			Transport:   "地铁与步行",
		})
	}

	items := make([]Cost, 0, days+2)
	var total int64
	for d := 0; d < days; d++ {
		amount := int64(25000 + (d%3)*5000)
		items = append(items, Cost{
			Label:       fmt.Sprintf("第%d天餐饮与门票", d+1),
			AmountMinor: amount,
		})
		total += amount
	}
	items = append(items, Cost{Label: "城际交通", AmountMinor: 40000})
	total += 40000

	lodgingNeeded := days > 1
	var lodging []Stay
	if lodgingNeeded {
		lodging = []Stay{{
			Place:    "市中心酒店",
			CheckIn:  startDay.Format(time.DateOnly),
			CheckOut: endDay.Format(time.DateOnly),
		}}
	}

	retrievedAt := time.Date(2027, 3, 15, 10, 0, 0, 0, time.UTC)
	sources := []Source{
		{
			URL:         "https://travel.example.com/guide",
			Title:       "出行参考指南",
			Excerpt:     "开放时间与门票价格参考",
			RetrievedAt: retrievedAt,
		},
		{
			URL:         "https://transit.example.com/metro",
			Title:       "公共交通线路",
			Excerpt:     "市区地铁运营时间",
			RetrievedAt: retrievedAt,
		},
	}

	facts := make([]Fact, 0, days)
	for d := 0; d < days; d++ {
		facts = append(facts, Fact{
			Claim:      fmt.Sprintf("第%d天主要景点开放时间为08:30-17:30", d+1),
			SourceURLs: []string{sources[d%len(sources)].URL},
			Pending:    false,
			Note:       "出发前再确认节假日调整",
		})
	}

	assumptions := []Assumption{
		{ID: "budget", Text: "预算包含所有成员门票与当地交通"},
		{ID: "pace", Text: "每日行程保持中等节奏"},
	}

	maxBudget := total + 50000
	return Draft{
		Title:        fmt.Sprintf("%d天%d项标准行程方案", days, activityCount),
		Timezone:     "Asia/Shanghai",
		StartDate:    startDay.Format(time.DateOnly),
		EndDate:      endDay.Format(time.DateOnly),
		Participants: 4,
		Destinations: []string{"杭州", "苏州"},
		Requirements: []string{"每日行程不跨午夜", "预算可控"},
		Constraints: Constraints{
			EarliestDate:         startDay.Format(time.DateOnly),
			LatestDate:           endDay.Format(time.DateOnly),
			MaxBudgetMinor:       &maxBudget,
			RequiredDestinations: []string{"杭州"},
		},
		Unresolved:    []string{},
		Activities:    activities,
		Budget:        Budget{Currency: "CNY", TotalMinor: total, Items: items},
		LodgingNeeded: &lodgingNeeded,
		Lodging:       lodging,
		Assumptions:   assumptions,
		Facts:         facts,
		Sources:       sources,
	}
}

func TestBenchmarkDraftsValid(t *testing.T) {
	for _, size := range benchPlanSizes {
		t.Run(size.name, func(t *testing.T) {
			d := makeBenchmarkDraft(size.days, size.activities)
			if len(d.Activities) != size.activities {
				t.Fatalf("activities = %d; want %d", len(d.Activities), size.activities)
			}
			if problems := d.Problems(); len(problems) != 0 {
				t.Fatalf("unexpected problems before normalize: %v", problems)
			}
			d.Normalize()
			if problems := d.Problems(); len(problems) != 0 {
				t.Fatalf("unexpected problems after normalize: %v", problems)
			}
		})
	}
}

func BenchmarkNormalize(b *testing.B) {
	for _, size := range benchPlanSizes {
		b.Run(size.name, func(b *testing.B) {
			base := makeBenchmarkDraft(size.days, size.activities)
			base.Budget.Currency = " cny "
			factsBuf := make([]Fact, len(base.Facts))

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				copy(factsBuf, base.Facts)
				d := base
				d.Facts = factsBuf
				d.Normalize()
			}
		})
	}
}

func BenchmarkProblems(b *testing.B) {
	for _, size := range benchPlanSizes {
		b.Run(size.name, func(b *testing.B) {
			d := makeBenchmarkDraft(size.days, size.activities)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if problems := d.Problems(); len(problems) != 0 {
					b.Fatalf("unexpected problems: %v", problems)
				}
			}
		})
	}
}
