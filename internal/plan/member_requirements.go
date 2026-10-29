package plan

import (
	"fmt"
	"strings"
	"time"
)

type MemberRequirementStrength string

const (
	HardRequirement MemberRequirementStrength = "hard"
	SoftRequirement MemberRequirementStrength = "soft"
)

type MemberRequirementStatus string

const (
	ActiveRequirement    MemberRequirementStatus = "active"
	WithdrawnRequirement MemberRequirementStatus = "withdrawn"
)

type MemberConstraintKind string

const (
	EarliestDateConstraint        MemberConstraintKind = "earliest_date"
	LatestDateConstraint          MemberConstraintKind = "latest_date"
	MaxBudgetMinorConstraint      MemberConstraintKind = "max_budget_minor"
	RequiredDestinationConstraint MemberConstraintKind = "required_destination"
)

type MemberConstraint struct {
	Kind        MemberConstraintKind `json:"kind"`
	Value       string               `json:"value,omitempty"`
	AmountMinor *int64               `json:"amount_minor,omitempty"`
}

type MemberRequirement struct {
	ID         string                    `json:"id"`
	MemberID   string                    `json:"member_id"`
	Strength   MemberRequirementStrength `json:"strength"`
	Status     MemberRequirementStatus   `json:"status"`
	Text       string                    `json:"text"`
	Constraint *MemberConstraint         `json:"constraint,omitempty"`
}

// CheckMemberRequirements reports every active hard requirement that a plan
// candidate does not satisfy. Callers validate plan completeness separately.
func CheckMemberRequirements(candidate Draft, requirements []MemberRequirement) []string {
	start, startErr := time.Parse(time.DateOnly, candidate.StartDate)
	end, endErr := time.Parse(time.DateOnly, candidate.EndDate)
	problems := []string{}

	for _, requirement := range requirements {
		if requirement.Status != ActiveRequirement ||
			requirement.Strength != HardRequirement ||
			requirement.Constraint == nil {
			continue
		}
		constraint := requirement.Constraint
		switch constraint.Kind {
		case EarliestDateConstraint:
			required, err := time.Parse(time.DateOnly, constraint.Value)
			if err != nil || startErr != nil || start.Before(required) {
				problems = append(problems, "plan starts before member requirement: "+constraint.Value)
			}
		case LatestDateConstraint:
			required, err := time.Parse(time.DateOnly, constraint.Value)
			if err != nil || endErr != nil || end.After(required) {
				problems = append(problems, "plan ends after member requirement: "+constraint.Value)
			}
		case MaxBudgetMinorConstraint:
			if constraint.AmountMinor == nil || candidate.Budget.TotalMinor > *constraint.AmountMinor {
				problems = append(problems, "plan exceeds a member budget requirement")
			}
		case RequiredDestinationConstraint:
			if !containsRequirementText(candidate.Destinations, constraint.Value) {
				problems = append(problems, "required destination is missing: "+constraint.Value)
			}
		default:
			problems = append(problems, fmt.Sprintf("unsupported member constraint: %s", constraint.Kind))
		}
	}
	return problems
}

func containsRequirementText(values []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), target) {
			return true
		}
	}
	return false
}
