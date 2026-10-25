package api

import (
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
)

func contractUser(value user.User) generated.User {
	return generated.User{Id: value.ID, Email: value.Email, Role: generated.UserRole(value.Role), CreatedAt: value.CreatedAt}
}

func contractSession(value user.Session) generated.Session {
	return generated.Session{Token: value.Token, ExpiresAt: value.ExpiresAt, User: contractUser(value.User)}
}

func contractTrip(value trip.Trip) generated.Trip {
	return generated.Trip{
		Id: value.ID, OwnerId: value.OwnerID, Idea: value.Idea, Revision: value.Revision,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt,
	}
}

func contractTripList(values []trip.Trip) generated.TripList {
	result := make([]generated.Trip, 0, len(values))
	for _, value := range values {
		result = append(result, contractTrip(value))
	}
	return generated.TripList{Trips: result}
}

func contractPlanning(value planning.State) generated.PlanningState {
	messages := make([]generated.PlanningMessage, 0, len(value.Messages))
	for _, message := range value.Messages {
		messages = append(messages, generated.PlanningMessage{
			Role: generated.PlanningMessageRole(message.Role), Content: message.Content,
		})
	}
	return generated.PlanningState{
		Revision: value.Revision, Messages: messages, Draft: contractDraftPtr(value.Draft),
		ConfirmedAssumptions: append([]string{}, value.Confirmed...),
		Problems:             append([]string{}, value.Problems...),
		Published:            contractVersion(value.Published),
	}
}

func contractVersion(value *planning.Version) *generated.PublishedPlan {
	if value == nil {
		return nil
	}
	return &generated.PublishedPlan{
		Number:               generated.PublishedPlanNumber(value.Number),
		Plan:                 contractDraft(value.Draft),
		ConfirmedAssumptions: append([]string{}, value.Confirmed...),
		PublisherId:          value.PublisherID,
		PublishedAt:          value.PublishedAt,
	}
}

func contractDraftPtr(value *plan.Draft) *generated.PlanDraft {
	if value == nil {
		return nil
	}
	result := contractDraft(*value)
	return &result
}

func contractDraft(value plan.Draft) generated.PlanDraft {
	activities := make([]generated.PlanActivity, 0, len(value.Activities))
	for _, activity := range value.Activities {
		activities = append(activities, generated.PlanActivity{
			Start: activity.Start, End: activity.End, Location: activity.Location,
			Description: activity.Description, Transport: activity.Transport,
		})
	}
	costs := make([]generated.PlanCost, 0, len(value.Budget.Items))
	for _, cost := range value.Budget.Items {
		costs = append(costs, generated.PlanCost{Label: cost.Label, AmountMinor: cost.AmountMinor})
	}
	stays := make([]generated.PlanStay, 0, len(value.Lodging))
	for _, stay := range value.Lodging {
		stays = append(stays, generated.PlanStay{Place: stay.Place, CheckIn: stay.CheckIn, CheckOut: stay.CheckOut})
	}
	assumptions := make([]generated.PlanAssumption, 0, len(value.Assumptions))
	for _, assumption := range value.Assumptions {
		assumptions = append(assumptions, generated.PlanAssumption{Id: assumption.ID, Text: assumption.Text})
	}
	facts := make([]generated.PlanFact, 0, len(value.Facts))
	for _, fact := range value.Facts {
		facts = append(facts, generated.PlanFact{
			Claim: fact.Claim, SourceUrls: append([]string{}, fact.SourceURLs...),
			Pending: fact.Pending, Note: fact.Note,
		})
	}
	sources := make([]generated.PlanSource, 0, len(value.Sources))
	for _, source := range value.Sources {
		sources = append(sources, generated.PlanSource{
			Url: source.URL, Title: source.Title, Excerpt: source.Excerpt, RetrievedAt: source.RetrievedAt,
		})
	}
	return generated.PlanDraft{
		Title: value.Title, Timezone: value.Timezone, StartDate: value.StartDate, EndDate: value.EndDate,
		Participants: value.Participants, Destinations: append([]string{}, value.Destinations...),
		Requirements: append([]string{}, value.Requirements...),
		Constraints: generated.PlanConstraints{
			EarliestDate: value.Constraints.EarliestDate, LatestDate: value.Constraints.LatestDate,
			MaxBudgetMinor:       value.Constraints.MaxBudgetMinor,
			RequiredDestinations: append([]string{}, value.Constraints.RequiredDestinations...),
		},
		Unresolved: append([]string{}, value.Unresolved...), Activities: activities,
		Budget:        generated.PlanBudget{Currency: value.Budget.Currency, TotalMinor: value.Budget.TotalMinor, Items: costs},
		LodgingNeeded: value.LodgingNeeded, Lodging: stays, Assumptions: assumptions, Facts: facts, Sources: sources,
	}
}
func contractCreatedInvitation(
	value collaboration.CreatedInvitation,
) generated.CreatedInvitation {
	return generated.CreatedInvitation{
		Id:        value.Invitation.ID,
		TripId:    value.Invitation.TripID,
		Token:     value.Token,
		CreatedAt: value.Invitation.CreatedAt,
		ExpiresAt: value.Invitation.ExpiresAt,
	}
}
func contractInvitationPreview(
	value collaboration.Preview,
) generated.InvitationPreview {
	return generated.InvitationPreview{
		TripId:  value.TripID,
		Idea:    value.Idea,
		Version: *contractVersion(&value.Version),
	}
}
func contractSharedPlan(value sharedplan.State) generated.SharedPlan {
	return generated.SharedPlan{
		TripId:               value.TripID,
		Revision:             value.Revision,
		Plan:                 contractDraft(value.Plan),
		ConfirmedAssumptions: append([]string{}, value.Confirmed...),
		EditorId:             value.EditorID,
		UpdatedAt:            value.UpdatedAt,
	}
}
