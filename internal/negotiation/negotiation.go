// Package negotiation coordinates collaborative requirements, discussion,
// positions, place candidates, and plan proposals.
package negotiation

import (
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

type Requirement = plan.MemberRequirement
type Strength = plan.MemberRequirementStrength
type RequirementStatus = plan.MemberRequirementStatus
type ConstraintKind = plan.MemberConstraintKind
type Constraint = plan.MemberConstraint

const (
	Hard                = plan.HardRequirement
	Soft                = plan.SoftRequirement
	Active              = plan.ActiveRequirement
	Withdrawn           = plan.WithdrawnRequirement
	EarliestDate        = plan.EarliestDateConstraint
	LatestDate          = plan.LatestDateConstraint
	MaxBudgetMinor      = plan.MaxBudgetMinorConstraint
	RequiredDestination = plan.RequiredDestinationConstraint
)

type Member struct {
	ID     string `json:"user_id"`
	IsSelf bool   `json:"is_self"`
}

type Stance string

const (
	Support  Stance = "support"
	Oppose   Stance = "oppose"
	Withdrew Stance = "withdraw"
)

type Position struct {
	MemberID string
	Stance   Stance
}

type PositionSummary struct {
	Supporters []string
	Opposers   []string
	Undeclared []string
}

// SummarizePositions derives support only from explicit current positions.
// Positions for people who are no longer members are ignored.
func SummarizePositions(members []Member, positions []Position) PositionSummary {
	stanceByMember := make(map[string]Stance, len(positions))
	for _, position := range positions {
		stanceByMember[position.MemberID] = position.Stance
	}
	summary := PositionSummary{
		Supporters: []string{},
		Opposers:   []string{},
		Undeclared: []string{},
	}
	for _, member := range members {
		switch stanceByMember[member.ID] {
		case Support:
			summary.Supporters = append(summary.Supporters, member.ID)
		case Oppose:
			summary.Opposers = append(summary.Opposers, member.ID)
		default:
			summary.Undeclared = append(summary.Undeclared, member.ID)
		}
	}
	return summary
}

// CheckPlan reports active hard requirements that a candidate plan does not
// satisfy. Callers validate the plan's own completeness separately.
func CheckPlan(candidate plan.Draft, requirements []Requirement) []string {
	return plan.CheckMemberRequirements(candidate, requirements)
}
