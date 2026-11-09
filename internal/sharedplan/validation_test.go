package sharedplan

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

func TestValidatePlan(t *testing.T) {
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		change    func(*plan.Draft)
		confirmed []string
		want      error
	}{
		{
			name:      "complete and confirmed",
			confirmed: []string{"budget"},
		},
		{
			name: "missing title",
			change: func(d *plan.Draft) {
				d.Title = ""
			},
			confirmed: []string{"budget"},
			want:      fault.Invalid,
		},
		{
			name: "pending information todo",
			change: func(d *plan.Draft) {
				d.Todos = append(d.Todos, plan.Todo{ID: "transport", Kind: plan.InformationTodo, Subject: plan.TransportSubject, Title: "补充交通安排", Status: plan.TodoPending, BlocksPublish: true})
			},
			confirmed: []string{"budget"},
			want:      fault.Conflict,
		},
		{
			name: "missing confirmation",
			want: fault.Conflict,
		},
		{
			name:      "unknown confirmation",
			confirmed: []string{"not-in-plan"},
			want:      fault.Invalid,
		},
		{
			name:      "duplicate confirmation",
			confirmed: []string{"budget", "budget"},
			want:      fault.Invalid,
		},
		{
			name: "new decision needs confirmation",
			change: func(d *plan.Draft) {
				d.Todos = append(d.Todos, plan.Todo{
					ID:    "transport",
					Title: "确认公共交通", Description: "同行者都可以乘坐公共交通", Kind: plan.ConfirmationTodo, Subject: plan.TransportSubject, Status: plan.TodoPending, BlocksPublish: true,
				})
			},
			confirmed: []string{"budget"},
			want:      fault.Conflict,
		},
		{
			name: "no confirmation todos need no approval",
			change: func(d *plan.Draft) {
				d.Todos = nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var draft plan.Draft
			if err := json.Unmarshal(data, &draft); err != nil {
				t.Fatal(err)
			}
			if tt.change != nil {
				tt.change(&draft)
			}

			err := ValidateCandidatePlan(draft, tt.confirmed)
			if !errors.Is(err, tt.want) {
				t.Fatalf("expected %v, got %v", tt.want, err)
			}
		})
	}
}
func TestValidateExistingConstraints(t *testing.T) {
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var current plan.Draft
	if err := json.Unmarshal(data, &current); err != nil {
		t.Fatal(err)
	}

	maximum := current.Budget.TotalMinor + 10000
	current.Constraints.MaxBudgetMinor = &maximum
	current.Constraints.EarliestDate = current.StartDate
	current.Constraints.LatestDate = current.EndDate
	current.Constraints.RequiredDestinations = append(
		[]string{}, current.Destinations...,
	)

	start, err := time.Parse(time.DateOnly, current.StartDate)
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.Parse(time.DateOnly, current.EndDate)
	if err != nil {
		t.Fatal(err)
	}

	baseline, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		change func(*plan.Draft)
		want   error
	}{
		{name: "unchanged"},
		{
			name: "change title",
			change: func(d *plan.Draft) {
				d.Title = "调整后的杭州一日游"
			},
		},
		{
			name: "tighten budget",
			change: func(d *plan.Draft) {
				limit := d.Budget.TotalMinor
				d.Constraints.MaxBudgetMinor = &limit
			},
		},
		{
			name: "remove earliest date",
			change: func(d *plan.Draft) {
				d.Constraints.EarliestDate = ""
			},
			want: fault.Invalid,
		},
		{
			name: "move earliest date earlier",
			change: func(d *plan.Draft) {
				d.Constraints.EarliestDate = start.AddDate(0, 0, -1).Format(time.DateOnly)
			},
			want: fault.Invalid,
		},
		{
			name: "remove latest date",
			change: func(d *plan.Draft) {
				d.Constraints.LatestDate = ""
			},
			want: fault.Invalid,
		},
		{
			name: "move latest date later",
			change: func(d *plan.Draft) {
				d.Constraints.LatestDate = end.AddDate(0, 0, 1).Format(time.DateOnly)
			},
			want: fault.Invalid,
		},
		{
			name: "remove budget limit",
			change: func(d *plan.Draft) {
				d.Constraints.MaxBudgetMinor = nil
			},
			want: fault.Invalid,
		},
		{
			name: "raise budget limit",
			change: func(d *plan.Draft) {
				limit := maximum + 1
				d.Constraints.MaxBudgetMinor = &limit
			},
			want: fault.Invalid,
		},
		{
			name: "change budget currency",
			change: func(d *plan.Draft) {
				if d.Budget.Currency == "USD" {
					d.Budget.Currency = "CNY"
				} else {
					d.Budget.Currency = "USD"
				}
			},
			want: fault.Invalid,
		},
		{
			name: "remove required destinations",
			change: func(d *plan.Draft) {
				d.Constraints.RequiredDestinations = nil
			},
			want: fault.Invalid,
		},
		{
			name: "replace existing requirements",
			change: func(d *plan.Draft) {
				d.Requirements = []string{"一条全新的要求"}
			},
			want: fault.Invalid,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var candidate plan.Draft
			if err := json.Unmarshal(baseline, &candidate); err != nil {
				t.Fatal(err)
			}
			if tt.change != nil {
				tt.change(&candidate)
			}

			if err := ValidateCandidatePlan(candidate, []string{"budget"}); err != nil {
				t.Fatalf("candidate must pass its own validation: %v", err)
			}

			err := ValidateExistingConstraints(current, candidate)
			if !errors.Is(err, tt.want) {
				t.Fatalf("expected %v, got %v", tt.want, err)
			}
		})
	}
}
