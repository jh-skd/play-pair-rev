package db

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Jason-skd/play-pair-rev/internal/db/internal/sqlc"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var _ negotiation.Repository = (*Store)(nil)

func mapMemberRequirement(row sqlc.TripMemberRequirement) plan.MemberRequirement {
	requirement := plan.MemberRequirement{
		ID: row.ID, MemberID: row.MemberID, Strength: plan.MemberRequirementStrength(row.Strength),
		Status: plan.MemberRequirementStatus(row.Status), Text: row.Text,
	}
	if row.ConstraintKind.Valid {
		constraint := &plan.MemberConstraint{Kind: plan.MemberConstraintKind(row.ConstraintKind.String)}
		if row.ConstraintValue.Valid {
			constraint.Value = row.ConstraintValue.String
		}
		if row.AmountMinor.Valid {
			amount := row.AmountMinor.Int64
			constraint.AmountMinor = &amount
		}
		requirement.Constraint = constraint
	}
	return requirement
}

func (s *Store) Snapshot(
	ctx context.Context, userID, tripID string, afterCursor int64,
) (negotiation.Snapshot, bool, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)

	project, err := q.GetNegotiationTrip(ctx, sqlc.GetNegotiationTripParams{ID: tripID, UserID: userID})
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	cursor, err := q.GetNegotiationCursor(ctx, tripID)
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	if afterCursor > cursor {
		return negotiation.Snapshot{}, false, fault.Invalid
	}
	if afterCursor != 0 && cursor == afterCursor {
		if err := tx.Commit(ctx); err != nil {
			return negotiation.Snapshot{}, false, databaseError(err)
		}
		return negotiation.Snapshot{}, false, nil
	}

	current, err := readSharedPlan(ctx, q, project.ID, project.Revision)
	if err != nil {
		return negotiation.Snapshot{}, false, err
	}
	memberRows, err := q.ListNegotiationMembers(ctx, sqlc.ListNegotiationMembersParams{
		UserID: userID, TripID: tripID,
	})
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	messageRows, err := q.ListRecentDiscussionMessages(ctx, sqlc.ListRecentDiscussionMessagesParams{
		TripID: tripID, Limit: 100,
	})
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	aiRows, err := q.ListRecentAICalls(ctx, sqlc.ListRecentAICallsParams{TripID: tripID, Limit: 20})
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	requirementRows, err := q.ListActiveMemberRequirements(ctx, tripID)
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	candidateRows, err := q.ListPlaceCandidates(ctx, tripID)
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	proposalRows, err := q.ListPlanProposals(ctx, tripID)
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	positionRows, err := q.ListCurrentPositions(ctx, tripID)
	if err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}

	snapshot := negotiation.Snapshot{
		TripID: tripID, Cursor: cursor, CurrentRevision: project.Revision,
		CurrentPlan: current.Plan, CurrentConfirmed: append([]string{}, current.Confirmed...),
		Members:  make([]negotiation.Member, 0, len(memberRows)),
		Messages: make([]negotiation.DiscussionMessage, 0, len(messageRows)),
		AICalls:  make([]negotiation.AICall, 0, len(aiRows)),
		Requirements: make(
			[]negotiation.Requirement, 0, len(requirementRows),
		),
		Candidates: make([]negotiation.Candidate, 0, len(candidateRows)),
		Proposals:  make([]negotiation.PlanProposal, 0, len(proposalRows)),
		Positions:  make([]negotiation.MemberPosition, 0, len(positionRows)),
	}
	for _, row := range memberRows {
		snapshot.Members = append(snapshot.Members, negotiation.Member{ID: row.UserID, IsSelf: row.IsSelf})
	}
	for _, row := range messageRows {
		snapshot.Messages = append(snapshot.Messages, mapDiscussionMessage(row))
	}
	for _, row := range aiRows {
		snapshot.AICalls = append(snapshot.AICalls, mapAICall(row))
	}
	for _, row := range requirementRows {
		snapshot.Requirements = append(snapshot.Requirements, mapMemberRequirement(row))
	}
	for _, row := range candidateRows {
		candidate, err := mapCandidate(row)
		if err != nil {
			return negotiation.Snapshot{}, false, err
		}
		snapshot.Candidates = append(snapshot.Candidates, candidate)
	}
	for _, row := range proposalRows {
		proposal, err := mapProposal(row)
		if err != nil {
			return negotiation.Snapshot{}, false, err
		}
		snapshot.Proposals = append(snapshot.Proposals, proposal)
	}
	for _, row := range positionRows {
		snapshot.Positions = append(snapshot.Positions, mapPosition(row))
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.Snapshot{}, false, databaseError(err)
	}
	return snapshot, true, nil
}

func mapDiscussionMessage(row sqlc.TripDiscussionMessage) negotiation.DiscussionMessage {
	message := negotiation.DiscussionMessage{
		ID: row.ID, Sequence: row.Sequence.Int64, Role: negotiation.DiscussionRole(row.Role),
		Content: row.Content, CreatedAt: row.CreatedAt.Time,
	}
	if row.AuthorID.Valid {
		message.AuthorID = row.AuthorID.String
	}
	if row.ReferenceType.Valid && row.ReferenceID.Valid {
		message.Reference = &negotiation.Reference{
			Type: negotiation.ReferenceType(row.ReferenceType.String), ID: row.ReferenceID.String,
		}
	}
	return message
}

func mapAICall(row sqlc.TripAiCall) negotiation.AICall {
	call := negotiation.AICall{
		ID: row.ID, Task: negotiation.AITask(row.Task), Status: negotiation.AICallStatus(row.Status),
		RequesterID: row.RequesterID, PromptMessageID: row.PromptMessageID, CreatedAt: row.CreatedAt.Time,
	}
	if row.ReplyMessageID.Valid {
		call.ReplyMessageID = row.ReplyMessageID.String
	}
	if row.FailureCode.Valid {
		call.FailureCode = row.FailureCode.String
	}
	if row.CompletedAt.Valid {
		completedAt := row.CompletedAt.Time
		call.CompletedAt = &completedAt
	}
	return call
}

func mapCandidate(row sqlc.TripPlaceCandidate) (negotiation.Candidate, error) {
	candidate := negotiation.Candidate{
		ID: row.ID, Name: row.Name, Status: negotiation.CandidateStatus(row.Status),
		SourceMessageIDs: append([]string{}, row.SourceMessageIds...), CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt.Time,
	}
	if row.ResolvedBy.Valid {
		candidate.ResolvedBy = row.ResolvedBy.String
	}
	if row.Reason.Valid {
		candidate.Reason = row.Reason.String
	}
	if row.ResolvedAt.Valid {
		resolvedAt := row.ResolvedAt.Time
		candidate.ResolvedAt = &resolvedAt
	}
	if row.PlaceID.Valid || row.PlaceName.Valid || row.Longitude.Valid ||
		row.Latitude.Valid || row.PlaceSource.Valid {
		if !row.PlaceID.Valid || !row.PlaceName.Valid ||
			!row.Longitude.Valid || !row.Latitude.Valid || !row.PlaceSource.Valid {
			return negotiation.Candidate{}, errors.New("decode candidate place: incomplete place")
		}
		candidate.Place = &geo.Place{
			ID: row.PlaceID.String, Name: row.PlaceName.String, Address: row.PlaceAddress.String,
			Coordinate: geo.Coordinate{Longitude: row.Longitude.Float64, Latitude: row.Latitude.Float64},
			Source:     row.PlaceSource.String,
		}
	}
	return candidate, nil
}

func mapProposal(row sqlc.TripPlanProposal) (negotiation.PlanProposal, error) {
	var stored storedVersion
	if err := json.Unmarshal(row.Payload, &stored); err != nil {
		return negotiation.PlanProposal{}, fmt.Errorf("decode plan proposal: %w", err)
	}
	problems := []string{}
	if err := json.Unmarshal(row.Problems, &problems); err != nil {
		return negotiation.PlanProposal{}, fmt.Errorf("decode plan proposal problems: %w", err)
	}
	proposal := negotiation.PlanProposal{
		ID: row.ID, AuthorID: row.AuthorID, Status: negotiation.ProposalStatus(row.Status),
		Source: negotiation.ProposalSource(row.Source), Plan: stored.Draft,
		ConfirmedAssumptions: stored.Confirmed, Problems: problems,
		CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}
	if row.AppliedRevision.Valid {
		proposal.AppliedRevision = row.AppliedRevision.Int64
	}
	return proposal, nil
}

func mapPosition(row sqlc.TripPositionEvent) negotiation.MemberPosition {
	return negotiation.MemberPosition{
		MemberID: row.MemberID, TargetType: negotiation.PositionTargetType(row.TargetType),
		TargetID: row.TargetID, Stance: negotiation.Stance(row.Stance), UpdatedAt: row.CreatedAt.Time,
	}
}

func (s *Store) Messages(
	ctx context.Context, userID, tripID string, limit int32, beforeSequence int64,
) ([]negotiation.DiscussionMessage, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if _, err := q.GetNegotiationTrip(ctx, sqlc.GetNegotiationTripParams{ID: tripID, UserID: userID}); err != nil {
		return nil, databaseError(err)
	}
	rows, err := q.ListDiscussionMessagesBefore(ctx, sqlc.ListDiscussionMessagesBeforeParams{
		TripID: tripID, BeforeSequence: beforeSequence, PageLimit: limit,
	})
	if err != nil {
		return nil, databaseError(err)
	}
	messages := make([]negotiation.DiscussionMessage, 0, len(rows))
	for _, row := range rows {
		messages = append(messages, mapDiscussionMessage(row))
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, databaseError(err)
	}
	return messages, nil
}

func (s *Store) CreateMessage(
	ctx context.Context, userID, tripID, content string, reference *negotiation.Reference,
) (negotiation.DiscussionMessage, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.DiscussionMessage{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.DiscussionMessage{}, err
	}
	if err := validateMessageReference(ctx, q, tripID, reference); err != nil {
		return negotiation.DiscussionMessage{}, err
	}
	row, err := q.CreateDiscussionMessage(ctx, sqlc.CreateDiscussionMessageParams{
		ID: randomID(), TripID: tripID, Role: string(negotiation.MemberMessage),
		AuthorID: pgtype.Text{String: userID, Valid: true}, Content: content,
		ReferenceType: referenceType(reference), ReferenceID: referenceID(reference),
	})
	if err != nil {
		return negotiation.DiscussionMessage{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "message", ObjectID: row.ID,
	}); err != nil {
		return negotiation.DiscussionMessage{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.DiscussionMessage{}, databaseError(err)
	}
	return mapDiscussionMessage(row), nil
}

func validateMessageReference(
	ctx context.Context, q *sqlc.Queries, tripID string, reference *negotiation.Reference,
) error {
	if reference == nil {
		return nil
	}
	var exists bool
	var err error
	switch reference.Type {
	case negotiation.CandidateReference:
		exists, err = q.CandidateExists(ctx, sqlc.CandidateExistsParams{TripID: tripID, ID: reference.ID})
	case negotiation.ProposalReference:
		exists, err = q.PendingProposalExists(ctx, sqlc.PendingProposalExistsParams{
			TripID: tripID, ID: reference.ID,
		})
	case negotiation.RevisionReference:
		var revision int64
		if _, scanErr := fmt.Sscan(reference.ID, &revision); scanErr != nil {
			return fault.Invalid
		}
		exists, err = q.PlanRevisionExists(ctx, sqlc.PlanRevisionExistsParams{
			TripID: tripID, TargetRevision: revision,
		})
	default:
		return fault.Invalid
	}
	if err != nil {
		return databaseError(err)
	}
	if !exists {
		return fault.NotFound
	}
	return nil
}

func referenceType(reference *negotiation.Reference) pgtype.Text {
	if reference == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: string(reference.Type), Valid: true}
}

func referenceID(reference *negotiation.Reference) pgtype.Text {
	if reference == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: reference.ID, Valid: true}
}

func (s *Store) CreateRequirement(
	ctx context.Context, userID, tripID, text string, strength negotiation.Strength,
	constraint *negotiation.Constraint,
) (negotiation.Requirement, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.Requirement{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if _, err := q.LockSharedPlanTrip(ctx, sqlc.LockSharedPlanTripParams{ID: tripID, UserID: userID}); err != nil {
		return negotiation.Requirement{}, databaseError(err)
	}
	params := sqlc.CreateMemberRequirementParams{
		ID: randomID(), TripID: tripID, MemberID: userID, Strength: string(strength), Text: text,
	}
	if constraint != nil {
		params.ConstraintKind = pgtype.Text{String: string(constraint.Kind), Valid: true}
		if constraint.Value != "" {
			params.ConstraintValue = pgtype.Text{String: constraint.Value, Valid: true}
		}
		if constraint.AmountMinor != nil {
			params.AmountMinor = pgtype.Int8{Int64: *constraint.AmountMinor, Valid: true}
		}
	}
	row, err := q.CreateMemberRequirement(ctx, params)
	if err != nil {
		return negotiation.Requirement{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "requirement", ObjectID: row.ID,
	}); err != nil {
		return negotiation.Requirement{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.Requirement{}, databaseError(err)
	}
	return mapMemberRequirement(row), nil
}

func (s *Store) WithdrawRequirement(ctx context.Context, userID, tripID, requirementID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if _, err := q.LockSharedPlanTrip(ctx, sqlc.LockSharedPlanTripParams{ID: tripID, UserID: userID}); err != nil {
		return databaseError(err)
	}
	row, err := q.WithdrawMemberRequirement(ctx, sqlc.WithdrawMemberRequirementParams{
		ID: requirementID, TripID: tripID, MemberID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return fault.NotFound
	}
	if err != nil {
		return databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "requirement_withdrawn", ObjectID: row.ID,
	}); err != nil {
		return databaseError(err)
	}
	return databaseError(tx.Commit(ctx))
}

func (s *Store) SetPosition(
	ctx context.Context, userID, tripID string, input negotiation.SetPositionInput,
) (negotiation.MemberPosition, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.MemberPosition{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.MemberPosition{}, err
	}
	var exists bool
	switch input.TargetType {
	case negotiation.CandidateTarget:
		exists, err = q.CandidateExists(ctx, sqlc.CandidateExistsParams{TripID: tripID, ID: input.TargetID})
	case negotiation.ProposalTarget:
		exists, err = q.PendingProposalExists(ctx, sqlc.PendingProposalExistsParams{
			TripID: tripID, ID: input.TargetID,
		})
	}
	if err != nil {
		return negotiation.MemberPosition{}, databaseError(err)
	}
	if !exists {
		return negotiation.MemberPosition{}, fault.NotFound
	}
	row, err := q.CreatePosition(ctx, sqlc.CreatePositionParams{
		TripID: tripID, MemberID: userID, TargetType: string(input.TargetType),
		TargetID: input.TargetID, Stance: string(input.Stance),
	})
	if err != nil {
		return negotiation.MemberPosition{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "position", ObjectID: fmt.Sprintf("%d", row.ID),
	}); err != nil {
		return negotiation.MemberPosition{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.MemberPosition{}, databaseError(err)
	}
	return mapPosition(row), nil
}

func (s *Store) CreateCandidate(
	ctx context.Context, userID, tripID string, candidate negotiation.Candidate,
) (negotiation.Candidate, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.Candidate{}, err
	}
	if err := validateCandidateSources(ctx, q, tripID, candidate.SourceMessageIDs); err != nil {
		return negotiation.Candidate{}, err
	}
	row, err := q.CreatePlaceCandidate(ctx, sqlc.CreatePlaceCandidateParams{
		ID: candidate.ID, TripID: tripID, Name: candidate.Name,
		SourceMessageIds: candidate.SourceMessageIDs, CreatedBy: userID,
	})
	if err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "candidate", ObjectID: row.ID,
	}); err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	return mapCandidate(row)
}

func validateCandidateSources(
	ctx context.Context, q *sqlc.Queries, tripID string, ids []string,
) error {
	unique := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || unique[id] {
			return fault.Invalid
		}
		unique[id] = true
	}
	count, err := q.CountDiscussionMessages(ctx, sqlc.CountDiscussionMessagesParams{
		TripID: tripID, Ids: ids,
	})
	if err != nil {
		return databaseError(err)
	}
	if int(count) != len(ids) {
		return fault.Invalid
	}
	return nil
}

func (s *Store) ResolveCandidate(
	ctx context.Context, userID, tripID, candidateID string, update negotiation.Candidate,
) (negotiation.Candidate, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.Candidate{}, err
	}
	var row sqlc.TripPlaceCandidate
	if update.Status == negotiation.CandidateResolved {
		place := update.Place
		if place == nil {
			return negotiation.Candidate{}, fault.Invalid
		}
		row, err = q.ResolvePlaceCandidate(ctx, sqlc.ResolvePlaceCandidateParams{
			PlaceID:      pgtype.Text{String: place.ID, Valid: true},
			PlaceName:    pgtype.Text{String: place.Name, Valid: true},
			PlaceAddress: pgtype.Text{String: place.Address, Valid: place.Address != ""},
			Longitude:    pgtype.Float8{Float64: place.Coordinate.Longitude, Valid: true},
			Latitude:     pgtype.Float8{Float64: place.Coordinate.Latitude, Valid: true},
			PlaceSource:  pgtype.Text{String: place.Source, Valid: true},
			ResolvedBy:   pgtype.Text{String: userID, Valid: true},
			Reason:       pgtype.Text{String: update.Reason, Valid: update.Reason != ""},
			ID:           candidateID, TripID: tripID,
		})
	} else {
		row, err = q.RejectPlaceCandidate(ctx, sqlc.RejectPlaceCandidateParams{
			ResolvedBy: pgtype.Text{String: userID, Valid: true},
			Reason:     pgtype.Text{String: update.Reason, Valid: update.Reason != ""},
			ID:         candidateID, TripID: tripID,
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return negotiation.Candidate{}, fault.NotFound
	}
	if err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "candidate_resolved", ObjectID: row.ID,
	}); err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.Candidate{}, databaseError(err)
	}
	return mapCandidate(row)
}

func (s *Store) CreateProposal(
	ctx context.Context, userID, tripID string, proposal negotiation.PlanProposal,
) (negotiation.PlanProposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.PlanProposal{}, err
	}
	payload, problems, err := encodeProposal(proposal)
	if err != nil {
		return negotiation.PlanProposal{}, err
	}
	row, err := q.CreatePlanProposal(ctx, sqlc.CreatePlanProposalParams{
		ID: proposal.ID, TripID: tripID, AuthorID: userID,
		Status: string(proposal.Status), Source: string(proposal.Source),
		Payload: payload, Problems: problems,
	})
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "proposal", ObjectID: row.ID,
	}); err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	return mapProposal(row)
}

func encodeProposal(proposal negotiation.PlanProposal) ([]byte, []byte, error) {
	payload, err := json.Marshal(storedVersion{
		Draft: proposal.Plan, Confirmed: proposal.ConfirmedAssumptions,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("encode plan proposal: %w", err)
	}
	problems, err := json.Marshal(proposal.Problems)
	if err != nil {
		return nil, nil, fmt.Errorf("encode plan proposal problems: %w", err)
	}
	return payload, problems, nil
}

func (s *Store) ConfirmProposal(
	ctx context.Context, userID, tripID, proposalID string, problems []string,
) (negotiation.PlanProposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.PlanProposal{}, err
	}
	encoded, err := json.Marshal(problems)
	if err != nil {
		return negotiation.PlanProposal{}, err
	}
	row, err := q.ConfirmPlanProposal(ctx, sqlc.ConfirmPlanProposalParams{
		Problems: encoded, ID: proposalID, TripID: tripID, AuthorID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return negotiation.PlanProposal{}, fault.Conflict
	}
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "proposal_confirmed", ObjectID: row.ID,
	}); err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	return mapProposal(row)
}

func (s *Store) ApplyProposal(
	ctx context.Context, userID, tripID, proposalID string, revision int64,
	validate func(plan.Draft, negotiation.PlanProposal, []plan.MemberRequirement) error,
) (negotiation.PlanProposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	project, err := q.LockSharedPlanTrip(ctx, sqlc.LockSharedPlanTripParams{ID: tripID, UserID: userID})
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	if project.Revision != revision {
		return negotiation.PlanProposal{}, fault.Conflict
	}
	row, err := q.LockPlanProposal(ctx, sqlc.LockPlanProposalParams{TripID: tripID, ID: proposalID})
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	proposal, err := mapProposal(row)
	if err != nil {
		return negotiation.PlanProposal{}, err
	}
	if proposal.AuthorID != userID {
		return negotiation.PlanProposal{}, fault.Forbidden
	}
	if proposal.Status != negotiation.ProposalPending {
		return negotiation.PlanProposal{}, fault.Conflict
	}
	requirementRows, err := q.ListActiveMemberRequirements(ctx, tripID)
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	requirements := make([]plan.MemberRequirement, 0, len(requirementRows))
	for _, row := range requirementRows {
		requirements = append(requirements, mapMemberRequirement(row))
	}
	current, err := readSharedPlan(ctx, q, tripID, project.Revision)
	if err != nil {
		return negotiation.PlanProposal{}, err
	}
	if err := validate(current.Plan, proposal, requirements); err != nil {
		message := "current plan or member requirements block this proposal"
		if errors.Is(err, fault.Invalid) {
			message = "proposal plan is structurally invalid"
		}
		problems, _ := json.Marshal([]string{message})
		_, updateErr := q.UpdatePlanProposalProblems(ctx, sqlc.UpdatePlanProposalProblemsParams{
			Problems: problems, ID: proposalID, TripID: tripID,
		})
		if updateErr != nil {
			return negotiation.PlanProposal{}, databaseError(updateErr)
		}
		if _, eventErr := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
			TripID: tripID, Kind: "proposal_blocked", ObjectID: proposalID,
		}); eventErr != nil {
			return negotiation.PlanProposal{}, databaseError(eventErr)
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return negotiation.PlanProposal{}, databaseError(commitErr)
		}
		return proposal, err
	}

	current.Plan = proposal.Plan
	current.Confirmed = append([]string{}, proposal.ConfirmedAssumptions...)
	payload, err := json.Marshal(storedVersion{Draft: current.Plan, Confirmed: current.Confirmed})
	if err != nil {
		return negotiation.PlanProposal{}, fmt.Errorf("encode shared plan proposal: %w", err)
	}
	advanced, err := q.AdvanceSharedPlanRevision(ctx, sqlc.AdvanceSharedPlanRevisionParams{
		ID: tripID, Revision: project.Revision,
	})
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	saved, err := q.CreateSharedPlanRevision(ctx, sqlc.CreateSharedPlanRevisionParams{
		TripID: tripID, Revision: advanced.Revision, Payload: payload, EditorID: userID,
	})
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	applied, err := q.ApplyPlanProposal(ctx, sqlc.ApplyPlanProposalParams{
		AppliedRevision: pgtype.Int8{Int64: saved.Revision, Valid: true},
		ID:              proposalID,
		TripID:          tripID,
		AuthorID:        userID,
	})
	if err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "proposal_applied", ObjectID: proposalID,
	}); err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.PlanProposal{}, databaseError(err)
	}
	return mapProposal(applied)
}

func (s *Store) WithdrawProposal(ctx context.Context, userID, tripID, proposalID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return err
	}
	row, err := q.WithdrawPlanProposal(ctx, sqlc.WithdrawPlanProposalParams{
		ID: proposalID, TripID: tripID, AuthorID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return fault.Conflict
	}
	if err != nil {
		return databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "proposal_withdrawn", ObjectID: row.ID,
	}); err != nil {
		return databaseError(err)
	}
	return databaseError(tx.Commit(ctx))
}

func (s *Store) StartAICall(
	ctx context.Context, userID, tripID string, task negotiation.AITask, prompt string,
) (negotiation.AICall, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.AICall{}, err
	}
	message, err := q.CreateDiscussionMessage(ctx, sqlc.CreateDiscussionMessageParams{
		ID: randomID(), TripID: tripID, Role: string(negotiation.MemberMessage),
		AuthorID: pgtype.Text{String: userID, Valid: true}, Content: prompt,
	})
	if err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	call, err := q.CreateAICall(ctx, sqlc.CreateAICallParams{
		ID: randomID(), TripID: tripID, RequesterID: userID,
		Task: string(task), Status: string(negotiation.AIPending),
		PromptMessageID: message.ID,
	})
	if err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "ai_call", ObjectID: call.ID,
	}); err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	return mapAICall(call), nil
}

func (s *Store) FailAICall(
	ctx context.Context, userID, tripID, callID, failureCode string,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return err
	}
	row, err := q.FailAICall(ctx, sqlc.FailAICallParams{
		FailureCode: pgtype.Text{String: failureCode, Valid: true},
		ID:          callID,
		TripID:      tripID,
	})
	if err != nil {
		return databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "ai_call_failed", ObjectID: row.ID,
	}); err != nil {
		return databaseError(err)
	}
	return databaseError(tx.Commit(ctx))
}

func (s *Store) CompleteAICall(
	ctx context.Context, userID, tripID, callID, reply string, candidates []negotiation.Candidate,
) (negotiation.AICall, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	defer rollback(tx)
	q := s.queries.WithTx(tx)
	if err := ensureNegotiationAccess(ctx, q, userID, tripID); err != nil {
		return negotiation.AICall{}, err
	}
	message, err := q.CreateDiscussionMessage(ctx, sqlc.CreateDiscussionMessageParams{
		ID: randomID(), TripID: tripID, Role: string(negotiation.AIMessage),
		Content: reply,
	})
	if err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	for _, candidate := range candidates {
		if err := validateCandidateSources(ctx, q, tripID, candidate.SourceMessageIDs); err != nil {
			return negotiation.AICall{}, err
		}
		if _, err := q.CreatePlaceCandidate(ctx, sqlc.CreatePlaceCandidateParams{
			ID: candidate.ID, TripID: tripID, Name: candidate.Name,
			SourceMessageIds: candidate.SourceMessageIDs, CreatedBy: userID,
		}); err != nil {
			return negotiation.AICall{}, databaseError(err)
		}
	}
	call, err := q.SucceedAICall(ctx, sqlc.SucceedAICallParams{
		ReplyMessageID: pgtype.Text{String: message.ID, Valid: true},
		ID:             callID,
		TripID:         tripID,
	})
	if err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	if _, err := q.CreateNegotiationEvent(ctx, sqlc.CreateNegotiationEventParams{
		TripID: tripID, Kind: "ai_reply", ObjectID: call.ID,
	}); err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return negotiation.AICall{}, databaseError(err)
	}
	return mapAICall(call), nil
}

func ensureNegotiationAccess(ctx context.Context, q *sqlc.Queries, userID, tripID string) error {
	_, err := q.GetNegotiationTrip(ctx, sqlc.GetNegotiationTripParams{ID: tripID, UserID: userID})
	if err != nil {
		return databaseError(err)
	}
	return nil
}

func randomID() string {
	return rand.Text()
}
