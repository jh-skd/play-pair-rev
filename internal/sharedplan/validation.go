package sharedplan

import (
	"strings"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

type SaveInput struct {
	Revision  int64
	Plan      plan.Draft
	Confirmed []string
}

// ValidateCandidatePlan only requires structural validity. Assumptions that are
// not yet confirmed stay provisional, matching the V1 publication rule; the
// confirmed list must still reference assumptions supplied by the plan.
func ValidateCandidatePlan(draft plan.Draft, confirmed []string) error {
	if len(draft.Problems()) != 0 {
		return fault.Invalid
	}
	if len(confirmed) > 100 {
		return fault.Invalid
	}

	available := make(map[string]bool, len(draft.Assumptions))
	for _, assumption := range draft.Assumptions {
		available[assumption.ID] = true
	}

	seen := make(map[string]bool, len(confirmed))
	for _, id := range confirmed {
		if !available[id] || seen[id] {
			return fault.Invalid
		}
		seen[id] = true
	}
	return nil
}

// ValidateExistingConstraints runs after the candidate passes ValidateCandidatePlan.
// Both plans therefore contain valid dates and internally consistent budgets.
func ValidateExistingConstraints(current, candidate plan.Draft) error {
	old := current.Constraints
	next := candidate.Constraints

	if old.EarliestDate != "" &&
		(next.EarliestDate == "" || next.EarliestDate < old.EarliestDate) {
		return fault.Invalid
	}
	if old.LatestDate != "" &&
		(next.LatestDate == "" || next.LatestDate > old.LatestDate) {
		return fault.Invalid
	}

	if old.MaxBudgetMinor != nil {
		if next.MaxBudgetMinor == nil ||
			*next.MaxBudgetMinor > *old.MaxBudgetMinor ||
			candidate.Budget.Currency != current.Budget.Currency {
			return fault.Invalid
		}
	}

	for _, destination := range old.RequiredDestinations {
		if !containsText(next.RequiredDestinations, destination) {
			return fault.Invalid
		}
	}
	for _, requirement := range current.Requirements {
		if !containsText(candidate.Requirements, requirement) {
			return fault.Invalid
		}
	}
	return nil
}

func containsText(values []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), target) {
			return true
		}
	}
	return false
}
