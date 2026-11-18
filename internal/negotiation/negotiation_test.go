package negotiation

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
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

type scriptedGenerator struct {
	outputs []PlanAssistantOutput
	errors  []error
	inputs  []PlanAssistantInput
}

func (g *scriptedGenerator) Discuss(context.Context, AIRequest) (DiscussionOutput, error) {
	return DiscussionOutput{Reply: "ok"}, nil
}

func (g *scriptedGenerator) AssistPlan(_ context.Context, input PlanAssistantInput) (PlanAssistantOutput, error) {
	g.inputs = append(g.inputs, input)
	index := len(g.inputs) - 1
	if index < len(g.errors) && g.errors[index] != nil {
		return PlanAssistantOutput{}, g.errors[index]
	}
	if index < len(g.outputs) {
		return g.outputs[index], nil
	}
	return PlanAssistantOutput{}, nil
}

func replacementDraft(location string) plan.Draft {
	start := time.Date(2027, 1, 25, 13, 30, 0, 0, time.FixedZone("JST", 9*60*60))
	return plan.Draft{
		Title: "北海道", StartDate: "2027-01-24", EndDate: "2027-02-03", Participants: 2,
		Activities: []plan.Activity{{
			Start: start, End: start.Add(3*time.Hour + 30*time.Minute),
			Location: location, Description: "参观", Transport: "地铁",
		}},
	}
}

func TestAssistPlanRetriesOnceWhenModelEchoesBasePlan(t *testing.T) {
	base := replacementDraft("白色恋人公园（西区）")
	next := replacementDraft("円山公園")
	generator := &scriptedGenerator{outputs: []PlanAssistantOutput{{Plan: base}, {Plan: next}}}
	service := &Service{generator: generator}

	output, err := service.assistPlanOutput(context.Background(), PlanAssistantInput{
		Instruction: "把白色恋人公园换成附近别的景点", Plan: base,
	})
	if err != nil {
		t.Fatalf("assist = %v", err)
	}
	if output.Plan.Activities[0].Location != "円山公園" {
		t.Fatalf("plan = %+v", output.Plan)
	}
	if len(generator.inputs) != 2 {
		t.Fatalf("calls = %d; want 2", len(generator.inputs))
	}
	if !strings.Contains(generator.inputs[1].Instruction, "上一次输出与基准计划完全相同") {
		t.Fatalf("retry instruction = %q", generator.inputs[1].Instruction)
	}
}

func TestAssistPlanReportsConflictWhenModelStillEchoesBasePlan(t *testing.T) {
	base := replacementDraft("白色恋人公园（西区）")
	generator := &scriptedGenerator{outputs: []PlanAssistantOutput{{Plan: base}, {Plan: base}}}
	service := &Service{generator: generator}

	_, err := service.assistPlanOutput(context.Background(), PlanAssistantInput{
		Instruction: "把白色恋人公园换成附近别的景点", Plan: base,
	})
	if !errors.Is(err, fault.Conflict) {
		t.Fatalf("err = %v; want conflict", err)
	}
	if len(generator.inputs) != 2 {
		t.Fatalf("calls = %d; want 2", len(generator.inputs))
	}
}

func TestAssistPlanDoesNotRetryARealEdit(t *testing.T) {
	base := replacementDraft("白色恋人公园（西区）")
	next := replacementDraft("円山公園")
	generator := &scriptedGenerator{outputs: []PlanAssistantOutput{{Plan: next}}}
	service := &Service{generator: generator}

	if _, err := service.assistPlanOutput(context.Background(), PlanAssistantInput{
		Instruction: "换成円山公園", Plan: base,
	}); err != nil {
		t.Fatalf("assist = %v", err)
	}
	if len(generator.inputs) != 1 {
		t.Fatalf("calls = %d; want 1", len(generator.inputs))
	}
}

func TestProposalHasChangesIgnoresAnIdenticalSuggestion(t *testing.T) {
	base := replacementDraft("白色恋人公园（西区）")
	if proposalHasChanges(base, []string{"a"}, PlanProposal{Plan: base, ConfirmedAssumptions: []string{"a"}}) {
		t.Fatal("an identical plan and assumption set has nothing to publish")
	}
	if !proposalHasChanges(base, nil, PlanProposal{Plan: replacementDraft("円山公園")}) {
		t.Fatal("a replaced activity is a real change")
	}
	if !proposalHasChanges(base, nil, PlanProposal{Plan: base, ConfirmedAssumptions: []string{"a"}}) {
		t.Fatal("a newly confirmed assumption is a real change")
	}
}
