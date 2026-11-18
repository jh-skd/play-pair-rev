package api

import (
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/Jason-skd/play-pair-rev/internal/weather"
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

func contractTripSummary(value trip.Summary) generated.Trip {
	result := contractTrip(value.Trip)
	pinned, status, title := value.Pinned, generated.TripStatus(value.Status), value.Title
	destinations, startDate, endDate := value.Destinations, value.StartDate, value.EndDate
	result.Pinned, result.Status, result.Title = &pinned, &status, &title
	result.Destinations, result.StartDate, result.EndDate = &destinations, &startDate, &endDate
	if value.CoverPublicID != "" {
		url, sourceName, sourceURL, author := "/covers/"+value.CoverPublicID, value.CoverName, value.CoverURL, value.CoverAuthor
		sourceType := generated.TripCoverSource(value.CoverSource)
		result.CoverUrl, result.CoverSourceName, result.CoverSourceUrl, result.CoverAuthor = &url, &sourceName, &sourceURL, &author
		result.CoverSourceType = &sourceType
	}
	if value.AutoCoverPublicID != "" {
		url, pageURL, author, license, source := "/trip-images/"+value.AutoCoverPublicID, value.AutoCoverPageURL, value.AutoCoverAuthor, value.AutoCoverLicense, value.AutoCoverProvider
		result.AutoCoverUrl, result.AutoCoverSourcePageUrl, result.AutoCoverAuthor = &url, &pageURL, &author
		result.AutoCoverLicense, result.AutoCoverSource = &license, &source
	}
	return result
}

func contractWeather(value weather.Forecast) generated.WeatherForecast {
	days := make([]generated.WeatherDay, 0, len(value.Days))
	for _, day := range value.Days {
		days = append(days, generated.WeatherDay{
			Date: day.Date, TextDay: day.TextDay, TextNight: day.TextNight,
			TempMax: day.TempMax, TempMin: day.TempMin, Icon: day.Icon, PrecipMm: day.Precip,
			PrecipitationProbability: day.Probability, ProbabilityKnown: day.ProbabilityKnown,
		})
	}
	return generated.WeatherForecast{Location: value.Location, Reference: &value.Reference, Days: days}
}

func contractCover(value trip.Cover) generated.TripCover {
	return generated.TripCover{
		ImageUrl:   "/covers/" + value.PublicID,
		SourceType: generated.TripCoverSource(value.SourceType),
		SourceName: value.SourceName,
		SourceUrl:  value.SourceURL,
		Author:     value.Author,
		UpdatedAt:  value.UpdatedAt,
	}
}

func contractTripList(values []trip.Summary) generated.TripList {
	result := make([]generated.Trip, 0, len(values))
	for _, value := range values {
		result = append(result, contractTripSummary(value))
	}
	return generated.TripList{Trips: result}
}

func contractPlanning(value planning.State) generated.PlanningState {
	messages := make([]generated.PlanningMessage, 0, len(value.Messages))
	for _, message := range value.Messages {
		messages = append(messages, generated.PlanningMessage{
			Role: generated.PlanningMessageRole(message.Role), Content: message.Content,
			Question: contractQuestion(message.Question),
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

func contractDiscussionMessage(value negotiation.DiscussionMessage) generated.DiscussionMessage {
	message := generated.DiscussionMessage{
		Id: value.ID, Sequence: value.Sequence,
		Role: generated.DiscussionMessageRole(value.Role), Content: value.Content,
		CreatedAt: value.CreatedAt,
	}
	if value.AuthorID != "" {
		author := value.AuthorID
		message.AuthorId = &author
	}
	if value.Reference != nil {
		referenceType := generated.DiscussionReferenceType(value.Reference.Type)
		referenceID := value.Reference.ID
		message.ReferenceType = &referenceType
		message.ReferenceId = &referenceID
	}
	return message
}

func contractAICall(value negotiation.AICall) generated.AICall {
	call := generated.AICall{
		Id: value.ID, Task: generated.DiscussionAITask(value.Task),
		Status: generated.AICallStatus(value.Status), RequesterId: value.RequesterID,
		CreatedAt: value.CreatedAt, CompletedAt: value.CompletedAt,
	}
	if value.PromptMessageID != "" {
		prompt := value.PromptMessageID
		call.PromptMessageId = &prompt
	}
	if value.ReplyMessageID != "" {
		reply := value.ReplyMessageID
		call.ReplyMessageId = &reply
	}
	if value.FailureCode != "" {
		code := value.FailureCode
		call.FailureCode = &code
	}
	return call
}

func contractRequirement(value negotiation.Requirement) generated.MemberRequirement {
	requirement := generated.MemberRequirement{
		Id: value.ID, MemberId: value.MemberID,
		Strength: generated.MemberRequirementStrength(value.Strength),
		Status:   generated.MemberRequirementStatus(value.Status), Text: value.Text,
	}
	if value.Constraint != nil {
		constraint := &generated.MemberConstraint{
			Kind:        generated.MemberConstraintKind(value.Constraint.Kind),
			AmountMinor: value.Constraint.AmountMinor,
		}
		if value.Constraint.Value != "" {
			text := value.Constraint.Value
			constraint.Value = &text
		}
		requirement.Constraint = constraint
	}
	return requirement
}

func contractCandidate(value negotiation.Candidate) generated.PlaceCandidate {
	candidate := generated.PlaceCandidate{
		Id: value.ID, Name: value.Name, Status: generated.CandidateStatus(value.Status),
		SourceMessageIds: append([]string{}, value.SourceMessageIDs...),
		CreatedBy:        value.CreatedBy, CreatedAt: value.CreatedAt,
		ResolvedAt: value.ResolvedAt,
	}
	if value.ResolvedBy != "" {
		resolvedBy := value.ResolvedBy
		candidate.ResolvedBy = &resolvedBy
	}
	if value.Reason != "" {
		reason := value.Reason
		candidate.Reason = &reason
	}
	if value.Place != nil {
		place := contractPlace(*value.Place)
		candidate.Place = &place
	}
	return candidate
}

func contractPlace(value geo.Place) generated.Place {
	return generated.Place{
		Id: value.ID, Name: value.Name, Address: value.Address,
		Coordinate: generated.GeoCoordinate{
			Longitude: value.Coordinate.Longitude,
			Latitude:  value.Coordinate.Latitude,
		},
		Source: generated.PlaceSource(value.Source),
	}
}

func contractProposal(value negotiation.PlanProposal) generated.PlanProposal {
	proposal := generated.PlanProposal{
		Id: value.ID, AuthorId: value.AuthorID,
		Status: generated.PlanProposalStatus(value.Status),
		Source: generated.PlanProposalSource(value.Source), Plan: contractDraft(value.Plan),
		ConfirmedAssumptions: append([]string{}, value.ConfirmedAssumptions...),
		Problems:             append([]string{}, value.Problems...),
		CreatedAt:            value.CreatedAt, UpdatedAt: value.UpdatedAt,
	}
	if value.AppliedRevision > 0 {
		revision := value.AppliedRevision
		proposal.AppliedRevision = &revision
	}
	return proposal
}

func contractPosition(value negotiation.MemberPosition) generated.MemberPosition {
	return generated.MemberPosition{
		MemberId: value.MemberID, TargetType: generated.PositionTargetType(value.TargetType),
		TargetId: value.TargetID, Stance: generated.PositionStance(value.Stance),
		UpdatedAt: value.UpdatedAt,
	}
}

func contractNegotiationSnapshot(value negotiation.Snapshot) generated.NegotiationSnapshot {
	snapshot := generated.NegotiationSnapshot{
		TripId: value.TripID, Cursor: value.Cursor, CurrentRevision: value.CurrentRevision,
		CurrentPlan: contractDraft(value.CurrentPlan),
		PlanBlocked: value.PlanBlocked, Problems: append([]string{}, value.Problems...),
		Members:  make([]generated.MemberSummary, 0, len(value.Members)),
		Messages: make([]generated.DiscussionMessage, 0, len(value.Messages)),
		AiCalls:  make([]generated.AICall, 0, len(value.AICalls)),
		Requirements: make(
			[]generated.MemberRequirement, 0, len(value.Requirements),
		),
		Candidates: make([]generated.PlaceCandidate, 0, len(value.Candidates)),
		Proposals:  make([]generated.PlanProposal, 0, len(value.Proposals)),
		Positions:  make([]generated.MemberPosition, 0, len(value.Positions)),
		PositionSummaries: make(
			[]generated.TargetPositionSummary, 0, len(value.PositionSummaries),
		),
	}
	for _, member := range value.Members {
		snapshot.Members = append(snapshot.Members, generated.MemberSummary{
			UserId: member.ID, IsSelf: member.IsSelf,
		})
	}
	for _, message := range value.Messages {
		snapshot.Messages = append(snapshot.Messages, contractDiscussionMessage(message))
	}
	for _, call := range value.AICalls {
		snapshot.AiCalls = append(snapshot.AiCalls, contractAICall(call))
	}
	for _, requirement := range value.Requirements {
		snapshot.Requirements = append(snapshot.Requirements, contractRequirement(requirement))
	}
	for _, candidate := range value.Candidates {
		snapshot.Candidates = append(snapshot.Candidates, contractCandidate(candidate))
	}
	for _, proposal := range value.Proposals {
		snapshot.Proposals = append(snapshot.Proposals, contractProposal(proposal))
	}
	for _, position := range value.Positions {
		snapshot.Positions = append(snapshot.Positions, contractPosition(position))
	}
	for _, summary := range value.PositionSummaries {
		snapshot.PositionSummaries = append(snapshot.PositionSummaries,
			generated.TargetPositionSummary{
				TargetType: generated.PositionTargetType(summary.TargetType),
				TargetId:   summary.TargetID,
				Supporters: append([]string{}, summary.Supporters...),
				Opposers:   append([]string{}, summary.Opposers...),
				Undeclared: append([]string{}, summary.Undeclared...),
			})
	}
	return snapshot
}

func contractComparison(value sharedplan.Comparison) generated.VersionComparison {
	differences := make([]generated.VersionDifference, 0, len(value.Differences))
	for _, difference := range value.Differences {
		differences = append(differences, generated.VersionDifference{
			Path: difference.Path, Change: generated.VersionDifferenceChange(difference.Change),
			Before: difference.Before, After: difference.After,
		})
	}
	return generated.VersionComparison{
		TripId: value.TripID, FromRevision: value.FromRevision,
		ToRevision: value.ToRevision, Differences: differences,
	}
}

func contractQuestion(q *planning.Question) *generated.PlanningQuestion {
	if q == nil {
		return nil
	}
	options := make([]generated.PlanningOption, 0, len(q.Options))
	for _, option := range q.Options {
		options = append(options, generated.PlanningOption{Label: option.Label, Value: option.Value})
	}
	return &generated.PlanningQuestion{Kind: generated.PlanningQuestionKind(q.Kind), Field: generated.PlanningQuestionField(q.Field), Title: q.Title, Options: options}
}
