package api

import (
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
)

func sharedPlanInput(value generated.SaveSharedPlanRequest) sharedplan.SaveInput {
	return sharedplan.SaveInput{
		Revision:  value.Revision,
		Plan:      planDraftInput(value.Plan),
		Confirmed: append([]string{}, value.ConfirmedAssumptions...),
	}
}

func planDraftInput(source generated.PlanDraft) plan.Draft {
	draft := plan.Draft{
		Title:         source.Title,
		Timezone:      source.Timezone,
		StartDate:     source.StartDate,
		EndDate:       source.EndDate,
		Participants:  source.Participants,
		Destinations:  append([]string{}, source.Destinations...),
		Requirements:  append([]string{}, source.Requirements...),
		Unresolved:    append([]string{}, source.Unresolved...),
		LodgingNeeded: source.LodgingNeeded,
		Constraints: plan.Constraints{
			EarliestDate:         source.Constraints.EarliestDate,
			LatestDate:           source.Constraints.LatestDate,
			MaxBudgetMinor:       source.Constraints.MaxBudgetMinor,
			RequiredDestinations: append([]string{}, source.Constraints.RequiredDestinations...),
		},
		Budget: plan.Budget{
			Currency:   source.Budget.Currency,
			TotalMinor: source.Budget.TotalMinor,
		},
	}

	for _, activity := range source.Activities {
		draft.Activities = append(draft.Activities, plan.Activity{
			Start:       activity.Start,
			End:         activity.End,
			Location:    activity.Location,
			Description: activity.Description,
			Transport:   activity.Transport,
		})
	}
	for _, cost := range source.Budget.Items {
		draft.Budget.Items = append(draft.Budget.Items, plan.Cost{
			Label:       cost.Label,
			AmountMinor: cost.AmountMinor,
		})
	}
	for _, stay := range source.Lodging {
		draft.Lodging = append(draft.Lodging, plan.Stay{
			Place:    stay.Place,
			CheckIn:  stay.CheckIn,
			CheckOut: stay.CheckOut,
		})
	}
	for _, assumption := range source.Assumptions {
		draft.Assumptions = append(draft.Assumptions, plan.Assumption{
			ID:   assumption.Id,
			Text: assumption.Text,
		})
	}
	for _, fact := range source.Facts {
		draft.Facts = append(draft.Facts, plan.Fact{
			Claim:      fact.Claim,
			SourceURLs: append([]string{}, fact.SourceUrls...),
			Pending:    fact.Pending,
			Note:       fact.Note,
		})
	}
	for _, source := range source.Sources {
		draft.Sources = append(draft.Sources, plan.Source{
			URL:         source.Url,
			Title:       source.Title,
			Excerpt:     source.Excerpt,
			RetrievedAt: source.RetrievedAt,
		})
	}

	return draft
}
