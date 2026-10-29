package negotiation

import (
	"reflect"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

func TestCheckPlanHonorsEveryActiveHardRequirement(t *testing.T) {
	maxBudget := int64(50000)
	candidate := plan.Draft{
		StartDate: "2026-12-20",
		EndDate:   "2026-12-21",
		Destinations: []string{
			"杭州",
		},
		Budget: plan.Budget{Currency: "CNY", TotalMinor: 45000},
	}
	requirements := []Requirement{
		{
			ID: "earliest", MemberID: "alice", Strength: Hard, Status: Active,
			Constraint: &Constraint{Kind: EarliestDate, Value: "2026-12-20"},
		},
		{
			ID: "latest", MemberID: "bob", Strength: Hard, Status: Active,
			Constraint: &Constraint{Kind: LatestDate, Value: "2026-12-21"},
		},
		{
			ID: "budget", MemberID: "carol", Strength: Hard, Status: Active,
			Constraint: &Constraint{Kind: MaxBudgetMinor, AmountMinor: &maxBudget},
		},
		{
			ID: "destination", MemberID: "dave", Strength: Hard, Status: Active,
			Constraint: &Constraint{Kind: RequiredDestination, Value: "西湖"},
		},
	}

	got := CheckPlan(candidate, requirements)
	want := []string{"required destination is missing: 西湖"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plan problems = %v; want %v", got, want)
	}
}

func TestSummarizePositionsNeverTreatsSilenceAsSupport(t *testing.T) {
	members := []Member{{ID: "alice"}, {ID: "bob"}, {ID: "carol"}}
	positions := []Position{
		{MemberID: "alice", Stance: Support},
		{MemberID: "bob", Stance: Oppose},
	}

	got := SummarizePositions(members, positions)
	if !reflect.DeepEqual(got.Supporters, []string{"alice"}) ||
		!reflect.DeepEqual(got.Opposers, []string{"bob"}) ||
		!reflect.DeepEqual(got.Undeclared, []string{"carol"}) {
		t.Fatalf("position summary = %+v", got)
	}
}

func TestRequirementValidationKeepsHardConstraintsStructured(t *testing.T) {
	for _, test := range []struct {
		name  string
		input CreateRequirementInput
		valid bool
	}{
		{name: "structured hard", input: CreateRequirementInput{
			Strength: Hard, Text: "不去太早",
			Constraint: &Constraint{Kind: EarliestDate, Value: "2026-12-20"},
		}, valid: true},
		{name: "free text hard", input: CreateRequirementInput{
			Strength: Hard, Text: "必须方便",
		}},
		{name: "soft with typed constraint", input: CreateRequirementInput{
			Strength: Soft, Text: "最好少走路",
			Constraint: &Constraint{Kind: RequiredDestination, Value: "西湖"},
		}},
		{name: "invalid date", input: CreateRequirementInput{
			Strength: Hard, Text: "时间",
			Constraint: &Constraint{Kind: LatestDate, Value: "tomorrow"},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateRequirement(test.input)
			if (err == nil) != test.valid {
				t.Fatalf("validateRequirement() error = %v", err)
			}
		})
	}
}
