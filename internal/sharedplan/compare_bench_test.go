package sharedplan

import (
	"fmt"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

type benchPlanConfig struct {
	name           string
	days           int
	activities     int
	memberHardReqs int
}

var benchPlanConfigs = []benchPlanConfig{
	{name: "Small_3d_8a", days: 3, activities: 8, memberHardReqs: 4},
	{name: "Medium_7d_25a", days: 7, activities: 25, memberHardReqs: 12},
	{name: "Large_21d_80a", days: 21, activities: 80, memberHardReqs: 30},
}

func makeCompareBenchmarkDraft(days, activityCount int) plan.Draft {
	loc := time.FixedZone("CST", 8*3600)
	startDay := time.Date(2027, 4, 1, 0, 0, 0, 0, loc)
	endDay := startDay.AddDate(0, 0, days-1)

	activities := make([]plan.Activity, 0, activityCount)
	for i := 0; i < activityCount; i++ {
		dayIdx := (i * days) / activityCount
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
		activities = append(activities, plan.Activity{
			Start:       start,
			End:         end,
			Location:    fmt.Sprintf("景点-%02d", i+1),
			Description: fmt.Sprintf("第%d天行程安排%d：参观与步行游览", dayIdx+1, prevSameDay+1),
			Transport:   "地铁与步行",
		})
	}

	items := make([]plan.Cost, 0, days+1)
	var total int64
	for d := 0; d < days; d++ {
		amount := int64(25000 + (d%3)*5000)
		items = append(items, plan.Cost{
			Label:       fmt.Sprintf("第%d天餐饮与门票", d+1),
			AmountMinor: amount,
		})
		total += amount
	}
	items = append(items, plan.Cost{Label: "城际交通", AmountMinor: 40000})
	total += 40000

	lodgingNeeded := days > 1
	var lodging []plan.Stay
	if lodgingNeeded {
		lodging = []plan.Stay{{
			Place:    "市中心酒店",
			CheckIn:  startDay.Format(time.DateOnly),
			CheckOut: endDay.Format(time.DateOnly),
		}}
	}

	retrievedAt := time.Date(2027, 3, 15, 10, 0, 0, 0, time.UTC)
	sources := []plan.Source{
		{
			URL:         "https://travel.example.com/guide",
			Title:       "出行参考指南",
			Excerpt:     "开放时间与门票价格参考",
			RetrievedAt: retrievedAt,
		},
	}
	facts := make([]plan.Fact, 0, days)
	for d := 0; d < days; d++ {
		facts = append(facts, plan.Fact{
			Claim:      fmt.Sprintf("第%d天主要景点开放时间为08:30-17:30", d+1),
			SourceURLs: []string{sources[0].URL},
			Pending:    false,
			Note:       "出发前确认",
		})
	}

	maxBudget := total + 50000
	return plan.Draft{
		Title:        fmt.Sprintf("%d天%d项协作行程", days, activityCount),
		Timezone:     "Asia/Shanghai",
		StartDate:    startDay.Format(time.DateOnly),
		EndDate:      endDay.Format(time.DateOnly),
		Participants: 4,
		Destinations: []string{"杭州", "苏州"},
		Requirements: []string{"每日行程不跨午夜", "预算可控", "保留杭州行程"},
		Constraints: plan.Constraints{
			EarliestDate:         startDay.Format(time.DateOnly),
			LatestDate:           endDay.Format(time.DateOnly),
			MaxBudgetMinor:       &maxBudget,
			RequiredDestinations: []string{"杭州"},
		},
		Unresolved:    []string{},
		Activities:    activities,
		Budget:        plan.Budget{Currency: "CNY", TotalMinor: total, Items: items},
		LodgingNeeded: &lodgingNeeded,
		Lodging:       lodging,
		Assumptions: []plan.Assumption{
			{ID: "budget", Text: "预算包含所有成员门票与当地交通"},
			{ID: "pace", Text: "每日行程保持中等节奏"},
		},
		Facts:   facts,
		Sources: sources,
	}
}

func makeEditedDraft(before plan.Draft) plan.Draft {
	after := before
	after.Title = before.Title + "（修订版）"
	after.Destinations = append(append([]string{}, before.Destinations...), "乌镇")
	after.Requirements = append(append([]string{}, before.Requirements...), "优先公共交通")

	after.Activities = append([]plan.Activity{}, before.Activities...)
	if len(after.Activities) > 0 {
		after.Activities[0].Description += "（增加讲解）"
	}
	if len(after.Activities) > 2 {
		last := len(after.Activities) - 1
		after.Activities[last].Location += "·夜景"
	}

	after.Budget.Items = append([]plan.Cost{}, before.Budget.Items...)
	if len(after.Budget.Items) > 0 {
		after.Budget.Items[0].AmountMinor += 1500
		after.Budget.TotalMinor += 1500
	}
	return after
}

func makeMemberRequirements(draft plan.Draft, count int) []plan.MemberRequirement {
	reqs := make([]plan.MemberRequirement, 0, count)
	maxBudget := *draft.Constraints.MaxBudgetMinor
	for i := 0; i < count; i++ {
		req := plan.MemberRequirement{
			ID:       fmt.Sprintf("req-%02d", i+1),
			MemberID: fmt.Sprintf("member-%02d", (i%6)+1),
			Strength: plan.HardRequirement,
			Status:   plan.ActiveRequirement,
			Text:     fmt.Sprintf("成员硬约束-%02d", i+1),
		}
		switch i % 4 {
		case 0:
			req.Constraint = &plan.MemberConstraint{
				Kind:  plan.EarliestDateConstraint,
				Value: draft.StartDate,
			}
		case 1:
			req.Constraint = &plan.MemberConstraint{
				Kind:  plan.LatestDateConstraint,
				Value: draft.EndDate,
			}
		case 2:
			limit := maxBudget - int64(i*100)
			req.Constraint = &plan.MemberConstraint{
				Kind:        plan.MaxBudgetMinorConstraint,
				AmountMinor: &limit,
			}
		case 3:
			req.Constraint = &plan.MemberConstraint{
				Kind:  plan.RequiredDestinationConstraint,
				Value: draft.Destinations[0],
			}
		}
		reqs = append(reqs, req)
	}
	return reqs
}

func TestBenchmarkCompareAndValidationSanity(t *testing.T) {
	for _, cfg := range benchPlanConfigs {
		t.Run(cfg.name, func(t *testing.T) {
			before := makeCompareBenchmarkDraft(cfg.days, cfg.activities)
			after := makeEditedDraft(before)
			diffs := CompareDrafts(before, after)
			if len(diffs) < 4 {
				t.Fatalf("expected >=4 diffs, got %d", len(diffs))
			}
			if err := ValidateCandidatePlan(after, []string{"budget", "pace"}); err != nil {
				t.Fatalf("ValidateCandidatePlan failed: %v", err)
			}
			if err := ValidateExistingConstraints(before, after); err != nil {
				t.Fatalf("ValidateExistingConstraints failed: %v", err)
			}
			reqs := makeMemberRequirements(before, cfg.memberHardReqs)
			if problems := plan.CheckMemberRequirements(after, reqs); len(problems) != 0 {
				t.Fatalf("CheckMemberRequirements unexpected problems: %v", problems)
			}
		})
	}
}

func BenchmarkCompareDrafts(b *testing.B) {
	for _, cfg := range benchPlanConfigs {
		b.Run(cfg.name, func(b *testing.B) {
			before := makeCompareBenchmarkDraft(cfg.days, cfg.activities)
			after := makeEditedDraft(before)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				diffs := CompareDrafts(before, after)
				if len(diffs) == 0 {
					b.Fatal("expected non-empty diffs")
				}
			}
		})
	}
}

func BenchmarkValidateExistingConstraints(b *testing.B) {
	for _, cfg := range benchPlanConfigs {
		b.Run(cfg.name, func(b *testing.B) {
			before := makeCompareBenchmarkDraft(cfg.days, cfg.activities)
			after := makeEditedDraft(before)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := ValidateExistingConstraints(before, after); err != nil {
					b.Fatalf("unexpected constraint error: %v", err)
				}
			}
		})
	}
}

func BenchmarkCheckMemberRequirements(b *testing.B) {
	for _, cfg := range benchPlanConfigs {
		b.Run(fmt.Sprintf("%s_%dreq", cfg.name, cfg.memberHardReqs), func(b *testing.B) {
			before := makeCompareBenchmarkDraft(cfg.days, cfg.activities)
			after := makeEditedDraft(before)
			reqs := makeMemberRequirements(before, cfg.memberHardReqs)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if problems := plan.CheckMemberRequirements(after, reqs); len(problems) != 0 {
					b.Fatalf("unexpected problems: %v", problems)
				}
			}
		})
	}
}
