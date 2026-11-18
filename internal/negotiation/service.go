package negotiation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
)

type Generator interface {
	Discuss(context.Context, AIRequest) (DiscussionOutput, error)
	AssistPlan(context.Context, PlanAssistantInput) (PlanAssistantOutput, error)
}

type PlaceLookup interface {
	Place(context.Context, string) (geo.Place, error)
}

type Repository interface {
	Snapshot(context.Context, string, string, int64) (Snapshot, bool, error)
	Messages(context.Context, string, string, int32, int64) ([]DiscussionMessage, error)
	CreateMessage(context.Context, string, string, string, *Reference) (DiscussionMessage, error)
	CreateRequirement(context.Context, string, string, string, Strength, *Constraint) (Requirement, error)
	WithdrawRequirement(context.Context, string, string, string) error
	SetPosition(context.Context, string, string, SetPositionInput) (MemberPosition, error)
	CreateCandidate(context.Context, string, string, Candidate) (Candidate, error)
	ResolveCandidate(context.Context, string, string, string, Candidate) (Candidate, error)
	CreateProposal(context.Context, string, string, PlanProposal) (PlanProposal, error)
	ConfirmProposal(context.Context, string, string, string, []string) (PlanProposal, error)
	ApplyProposal(
		context.Context,
		string,
		string,
		string,
		int64,
		func(plan.Draft, PlanProposal, []plan.MemberRequirement) error,
	) (PlanProposal, error)
	WithdrawProposal(context.Context, string, string, string) error
	StartAICall(context.Context, string, string, AITask, string) (AICall, error)
	FailAICall(context.Context, string, string, string, string) error
	CompleteAICall(
		context.Context,
		string,
		string,
		string,
		string,
		[]Candidate,
	) (AICall, error)
}

type Service struct {
	repo      Repository
	generator Generator
	places    PlaceLookup
	timeout   time.Duration
	active    chan struct{}
	pow       interface {
		Verify(context.Context, pow.Proof, pow.Purpose, string, time.Time) error
		Required(context.Context, pow.Purpose, string) (bool, error)
	}
	quota interface {
		Reserve(context.Context, string, time.Time) (usage.Reservation, error)
		Release(context.Context, string) error
	}
}

func New(repo Repository, generator Generator, places PlaceLookup, timeout time.Duration) *Service {
	return &Service{
		repo: repo, generator: generator, places: places, timeout: timeout,
		active: make(chan struct{}, 8),
	}
}

func (s *Service) SetPoW(verifier interface {
	Verify(context.Context, pow.Proof, pow.Purpose, string, time.Time) error
	Required(context.Context, pow.Purpose, string) (bool, error)
}) {
	s.pow = verifier
}

func (s *Service) SetQuota(quota interface {
	Reserve(context.Context, string, time.Time) (usage.Reservation, error)
	Release(context.Context, string) error
}) {
	s.quota = quota
}

func (s *Service) Snapshot(
	ctx context.Context, userID, tripID string, afterCursor int64,
) (Snapshot, bool, error) {
	if userID == "" {
		return Snapshot{}, false, fault.Unauthenticated
	}
	if tripID == "" || afterCursor < 0 {
		return Snapshot{}, false, fault.Invalid
	}
	snapshot, changed, err := s.repo.Snapshot(ctx, userID, tripID, afterCursor)
	if err != nil || !changed {
		return snapshot, changed, err
	}
	return s.describe(snapshot), true, nil
}

func (s *Service) describe(snapshot Snapshot) Snapshot {
	visible := make([]PlanProposal, 0, len(snapshot.Proposals))
	for _, proposal := range snapshot.Proposals {
		if proposal.Status != ProposalAwaitingConfirmation ||
			proposal.AuthorID == currentMember(snapshot.Members) {
			visible = append(visible, proposal)
		}
	}
	snapshot.Proposals = visible
	snapshot.Problems = CheckPlan(snapshot.CurrentPlan, snapshot.Requirements)
	snapshot.PlanBlocked = len(snapshot.Problems) != 0
	snapshot.PositionSummaries = []TargetPositionSummary{}
	for _, candidate := range snapshot.Candidates {
		snapshot.PositionSummaries = append(snapshot.PositionSummaries,
			summarizeTarget(snapshot.Members, snapshot.Positions, CandidateTarget, candidate.ID))
	}
	for _, proposal := range snapshot.Proposals {
		if proposal.Status == ProposalWithdrawn {
			continue
		}
		snapshot.PositionSummaries = append(snapshot.PositionSummaries,
			summarizeTarget(snapshot.Members, snapshot.Positions, ProposalTarget, proposal.ID))
	}
	return snapshot
}

func currentMember(members []Member) string {
	for _, member := range members {
		if member.IsSelf {
			return member.ID
		}
	}
	return ""
}

func summarizeTarget(
	members []Member, positions []MemberPosition, targetType PositionTargetType, targetID string,
) TargetPositionSummary {
	relevant := make([]Position, 0, len(positions))
	for _, position := range positions {
		if position.TargetType == targetType && position.TargetID == targetID {
			relevant = append(relevant, Position{MemberID: position.MemberID, Stance: position.Stance})
		}
	}
	summary := SummarizePositions(members, relevant)
	return TargetPositionSummary{
		TargetType: targetType,
		TargetID:   targetID,
		Supporters: summary.Supporters,
		Opposers:   summary.Opposers,
		Undeclared: summary.Undeclared,
	}
}

func (s *Service) Messages(
	ctx context.Context, userID, tripID string, limit int32, beforeSequence int64,
) ([]DiscussionMessage, error) {
	if userID == "" {
		return nil, fault.Unauthenticated
	}
	if tripID == "" || limit < 1 || limit > 50 || beforeSequence < 0 {
		return nil, fault.Invalid
	}
	return s.repo.Messages(ctx, userID, tripID, limit, beforeSequence)
}

func (s *Service) CreateMessage(
	ctx context.Context, userID, tripID, content string, reference *Reference,
) (DiscussionMessage, error) {
	content = strings.TrimSpace(content)
	if userID == "" {
		return DiscussionMessage{}, fault.Unauthenticated
	}
	if tripID == "" || content == "" || utf8.RuneCountInString(content) > 4000 ||
		!validReference(reference) {
		return DiscussionMessage{}, fault.Invalid
	}
	return s.repo.CreateMessage(ctx, userID, tripID, content, reference)
}

func validReference(reference *Reference) bool {
	if reference == nil {
		return true
	}
	if strings.TrimSpace(reference.ID) == "" {
		return false
	}
	switch reference.Type {
	case CandidateReference, ProposalReference, RevisionReference:
		return true
	default:
		return false
	}
}

func (s *Service) CreateRequirement(
	ctx context.Context, userID, tripID string, input CreateRequirementInput,
) (Requirement, error) {
	if userID == "" {
		return Requirement{}, fault.Unauthenticated
	}
	if tripID == "" || validateRequirement(input) != nil {
		return Requirement{}, fault.Invalid
	}
	return s.repo.CreateRequirement(
		ctx, userID, tripID, strings.TrimSpace(input.Text), input.Strength, input.Constraint,
	)
}

func validateRequirement(input CreateRequirementInput) error {
	if input.Strength != Hard && input.Strength != Soft {
		return fault.Invalid
	}
	text := strings.TrimSpace(input.Text)
	if text == "" || utf8.RuneCountInString(text) > 1000 {
		return fault.Invalid
	}
	if input.Strength == Soft {
		if input.Constraint != nil {
			return fault.Invalid
		}
		return nil
	}
	if input.Constraint == nil {
		return fault.Invalid
	}
	constraint := input.Constraint
	switch constraint.Kind {
	case EarliestDate, LatestDate:
		if _, err := time.Parse(time.DateOnly, constraint.Value); err != nil {
			return fault.Invalid
		}
	case MaxBudgetMinor:
		if constraint.AmountMinor == nil || *constraint.AmountMinor < 0 {
			return fault.Invalid
		}
	case RequiredDestination:
		if strings.TrimSpace(constraint.Value) == "" {
			return fault.Invalid
		}
	default:
		return fault.Invalid
	}
	return nil
}

func (s *Service) WithdrawRequirement(ctx context.Context, userID, tripID, requirementID string) error {
	if userID == "" {
		return fault.Unauthenticated
	}
	if tripID == "" || strings.TrimSpace(requirementID) == "" {
		return fault.Invalid
	}
	return s.repo.WithdrawRequirement(ctx, userID, tripID, requirementID)
}

func (s *Service) SetPosition(
	ctx context.Context, userID, tripID string, input SetPositionInput,
) (MemberPosition, error) {
	if userID == "" {
		return MemberPosition{}, fault.Unauthenticated
	}
	if tripID == "" || !validPosition(input) {
		return MemberPosition{}, fault.Invalid
	}
	return s.repo.SetPosition(ctx, userID, tripID, input)
}

func validPosition(input SetPositionInput) bool {
	if strings.TrimSpace(input.TargetID) == "" {
		return false
	}
	switch input.TargetType {
	case CandidateTarget, ProposalTarget:
	default:
		return false
	}
	switch input.Stance {
	case Support, Oppose, Withdrew:
		return true
	default:
		return false
	}
}

func (s *Service) CreateCandidate(
	ctx context.Context, userID, tripID string, input CreateCandidateInput,
) (Candidate, error) {
	if userID == "" {
		return Candidate{}, fault.Unauthenticated
	}
	name := strings.TrimSpace(input.Name)
	if tripID == "" || name == "" || utf8.RuneCountInString(name) > 200 ||
		len(input.SourceMessageIDs) == 0 || len(input.SourceMessageIDs) > 20 {
		return Candidate{}, fault.Invalid
	}
	return s.repo.CreateCandidate(ctx, userID, tripID, Candidate{
		ID: rand.Text(), Name: name, Status: CandidateSuggested,
		SourceMessageIDs: append([]string{}, input.SourceMessageIDs...), CreatedBy: userID,
	})
}

func (s *Service) ResolveCandidate(
	ctx context.Context, userID, tripID, candidateID string, input ResolveCandidateInput,
) (Candidate, error) {
	if userID == "" {
		return Candidate{}, fault.Unauthenticated
	}
	if tripID == "" || candidateID == "" || utf8.RuneCountInString(input.Reason) > 1000 {
		return Candidate{}, fault.Invalid
	}
	update := Candidate{Status: CandidateResolved, ResolvedBy: userID, Reason: input.Reason}
	switch input.Outcome {
	case "resolved":
		if input.PlaceID == "" || s.places == nil {
			return Candidate{}, fault.Invalid
		}
		place, err := s.places.Place(ctx, input.PlaceID)
		if err != nil {
			return Candidate{}, err
		}
		update.Place = &place
	case "rejected":
		update.Status = CandidateRejected
	default:
		return Candidate{}, fault.Invalid
	}
	return s.repo.ResolveCandidate(ctx, userID, tripID, candidateID, update)
}

func (s *Service) CreateProposal(
	ctx context.Context, userID, tripID string, input CreateProposalInput,
) (PlanProposal, error) {
	if userID == "" {
		return PlanProposal{}, fault.Unauthenticated
	}
	if tripID == "" || !proposalSizeOK(input.Plan, input.ConfirmedAssumptions) {
		return PlanProposal{}, fault.Invalid
	}
	return s.repo.CreateProposal(ctx, userID, tripID, PlanProposal{
		ID: rand.Text(), AuthorID: userID, Status: ProposalAwaitingConfirmation,
		Source: MemberProposal, Plan: input.Plan,
		ConfirmedAssumptions: append([]string{}, input.ConfirmedAssumptions...),
		Problems:             []string{},
	})
}

func proposalSizeOK(candidate plan.Draft, confirmed []string) bool {
	if len(confirmed) > 100 {
		return false
	}
	encoded, err := json.Marshal(struct {
		Plan      plan.Draft `json:"plan"`
		Confirmed []string   `json:"confirmed_assumptions"`
	}{candidate, confirmed})
	return err == nil && len(encoded) <= 128<<10 && planSizeWithinLimits(candidate)
}

func planSizeWithinLimits(candidate plan.Draft) bool {
	return len(candidate.Destinations) <= 100 &&
		len(candidate.Requirements) <= 100 &&
		len(candidate.Unresolved) <= 100 &&
		len(candidate.Activities) <= 200 &&
		len(candidate.Budget.Items) <= 200 &&
		len(candidate.Lodging) <= 64 &&
		len(candidate.Assumptions) <= 100 &&
		len(candidate.Facts) <= 100 &&
		len(candidate.Sources) <= 30
}

func (s *Service) ConfirmProposal(
	ctx context.Context, userID, tripID, proposalID string,
) (PlanProposal, error) {
	if userID == "" {
		return PlanProposal{}, fault.Unauthenticated
	}
	if tripID == "" || proposalID == "" {
		return PlanProposal{}, fault.Invalid
	}
	snapshot, changed, err := s.repo.Snapshot(ctx, userID, tripID, 0)
	if err != nil || !changed {
		if err != nil {
			return PlanProposal{}, err
		}
		return PlanProposal{}, fault.NotFound
	}
	var proposal *PlanProposal
	for i := range snapshot.Proposals {
		if snapshot.Proposals[i].ID == proposalID &&
			snapshot.Proposals[i].AuthorID == userID {
			proposal = &snapshot.Proposals[i]
			break
		}
	}
	if proposal == nil || proposal.Status != ProposalAwaitingConfirmation {
		return PlanProposal{}, fault.Conflict
	}
	if proposal.AuthorID != userID {
		return PlanProposal{}, fault.Forbidden
	}
	if !proposalHasChanges(snapshot.CurrentPlan, snapshot.CurrentConfirmed, *proposal) {
		return PlanProposal{}, fault.Conflict
	}
	problems := proposalProblems(snapshot.CurrentPlan, *proposal, snapshot.Requirements)
	return s.repo.ConfirmProposal(ctx, userID, tripID, proposalID, problems)
}

// A suggestion that equals the shared plan has nothing to publish. Confirmed
// assumptions count as a real change because they travel with the proposal.
func proposalHasChanges(current plan.Draft, currentConfirmed []string, proposal PlanProposal) bool {
	if planChanged(current, proposal.Plan) {
		return true
	}
	if len(currentConfirmed) != len(proposal.ConfirmedAssumptions) {
		return true
	}
	left := append([]string{}, currentConfirmed...)
	right := append([]string{}, proposal.ConfirmedAssumptions...)
	sort.Strings(left)
	sort.Strings(right)
	for index := range left {
		if left[index] != right[index] {
			return true
		}
	}
	return false
}

func (s *Service) ApplyProposal(
	ctx context.Context, userID, tripID, proposalID string, revision int64,
) (PlanProposal, error) {
	if userID == "" {
		return PlanProposal{}, fault.Unauthenticated
	}
	if tripID == "" || proposalID == "" || revision < 1 {
		return PlanProposal{}, fault.Invalid
	}
	return s.repo.ApplyProposal(
		ctx, userID, tripID, proposalID, revision,
		func(current plan.Draft, proposal PlanProposal, requirements []plan.MemberRequirement) error {
			if err := sharedplan.ValidateCandidatePlan(proposal.Plan, proposal.ConfirmedAssumptions); err != nil {
				return fault.Invalid
			}
			if err := sharedplan.ValidateExistingConstraints(current, proposal.Plan); err != nil {
				return fault.Conflict
			}
			if len(CheckPlan(proposal.Plan, requirements)) != 0 {
				return fault.Conflict
			}
			return nil
		},
	)
}

func proposalProblems(current plan.Draft, proposal PlanProposal, requirements []Requirement) []string {
	problems := []string{}
	if err := sharedplan.ValidateCandidatePlan(proposal.Plan, proposal.ConfirmedAssumptions); err != nil {
		problems = append(problems, "plan is structurally incomplete or its confirmed assumptions are invalid")
	}
	if err := sharedplan.ValidateExistingConstraints(current, proposal.Plan); err != nil {
		problems = append(problems, "plan weakens a current shared-plan constraint")
	}
	problems = append(problems, CheckPlan(proposal.Plan, requirements)...)
	return problems
}

func (s *Service) WithdrawProposal(ctx context.Context, userID, tripID, proposalID string) error {
	if userID == "" {
		return fault.Unauthenticated
	}
	if tripID == "" || proposalID == "" {
		return fault.Invalid
	}
	return s.repo.WithdrawProposal(ctx, userID, tripID, proposalID)
}

func (s *Service) DiscussAI(
	ctx context.Context, userID, tripID string, task AITask, prompt string, proof *pow.Proof,
) (AICall, error) {
	prompt = strings.TrimSpace(prompt)
	if userID == "" {
		return AICall{}, fault.Unauthenticated
	}
	if tripID == "" || !validAITask(task) || prompt == "" || utf8.RuneCountInString(prompt) > 4000 {
		return AICall{}, fault.Invalid
	}
	finish, err := s.acquireAI()
	if err != nil {
		return AICall{}, err
	}
	defer finish()
	reservation, ctx, cancel, err := s.beginAI(ctx, userID, proof)
	if err != nil {
		return AICall{}, err
	}
	defer cancel()
	call, err := s.repo.StartAICall(ctx, userID, tripID, task, prompt)
	if err != nil {
		s.release(ctx, reservation)
		return AICall{}, err
	}
	snapshot, changed, err := s.repo.Snapshot(ctx, userID, tripID, 0)
	if err != nil || !changed {
		if err == nil {
			err = fault.NotFound
		}
		s.recordAIFailure(ctx, userID, tripID, call.ID, failureCode(err))
		return AICall{}, err
	}
	output, err := s.generator.Discuss(ctx, AIRequest{
		Task: task, Prompt: prompt, Plan: snapshot.CurrentPlan,
		Members: snapshot.Members, Messages: chronologicalMessages(snapshot.Messages),
		Requirements: snapshot.Requirements, Candidates: snapshot.Candidates,
	})
	if err != nil {
		s.recordAIFailure(ctx, userID, tripID, call.ID, failureCode(err))
		return AICall{}, err
	}
	reply := strings.TrimSpace(output.Reply)
	if reply == "" || utf8.RuneCountInString(reply) > 12000 {
		err := fmt.Errorf("AI reply: %w", fault.Unavailable)
		s.recordAIFailure(ctx, userID, tripID, call.ID, "invalid_output")
		return AICall{}, err
	}
	candidates, err := s.extractedCandidates(userID, snapshot.Messages, output.Candidates)
	if err != nil {
		s.recordAIFailure(ctx, userID, tripID, call.ID, "invalid_output")
		return AICall{}, err
	}
	complete, err := s.repo.CompleteAICall(ctx, userID, tripID, call.ID, reply, candidates)
	if err != nil {
		s.recordAIFailure(ctx, userID, tripID, call.ID, "persistence_failed")
		return AICall{}, err
	}
	return complete, nil
}

func validAITask(task AITask) bool {
	switch task {
	case AISummary, AIAnswer, AIRecommend, AIExtractPlaces:
		return true
	default:
		return false
	}
}

func failureCode(err error) string {
	switch {
	case errors.Is(err, fault.RateLimited):
		return "rate_limited"
	case errors.Is(err, fault.QuotaExceeded):
		return "quota_exceeded"
	case errors.Is(err, fault.Unavailable):
		return "dependency_unavailable"
	default:
		return "ai_failed"
	}
}

func (s *Service) recordAIFailure(
	ctx context.Context, userID, tripID, callID, failureCode string,
) {
	failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.repo.FailAICall(failureCtx, userID, tripID, callID, failureCode)
}

func (s *Service) extractedCandidates(
	userID string, messages []DiscussionMessage, values []ExtractedCandidate,
) ([]Candidate, error) {
	available := make(map[string]bool, len(messages))
	for _, message := range messages {
		available[message.ID] = true
	}
	result := make([]Candidate, 0, len(values))
	for _, value := range values {
		name := strings.TrimSpace(value.Name)
		if name == "" || utf8.RuneCountInString(name) > 200 ||
			len(value.SourceMessageIDs) == 0 || len(value.SourceMessageIDs) > 20 {
			return nil, fmt.Errorf("AI candidate: %w", fault.Unavailable)
		}
		for _, source := range value.SourceMessageIDs {
			if !available[source] {
				return nil, fmt.Errorf("AI candidate source: %w", fault.Unavailable)
			}
		}
		result = append(result, Candidate{
			ID: rand.Text(), Name: name, Status: CandidateSuggested,
			SourceMessageIDs: append([]string{}, value.SourceMessageIDs...), CreatedBy: userID,
		})
	}
	return result, nil
}

func (s *Service) AssistPlan(
	ctx context.Context, userID, tripID, instruction, baseProposalID string, proof *pow.Proof,
) (PlanProposal, error) {
	instruction = strings.TrimSpace(instruction)
	baseProposalID = strings.TrimSpace(baseProposalID)
	if userID == "" {
		return PlanProposal{}, fault.Unauthenticated
	}
	if tripID == "" || instruction == "" || utf8.RuneCountInString(instruction) > 4000 || utf8.RuneCountInString(baseProposalID) > 64 {
		return PlanProposal{}, fault.Invalid
	}
	finish, err := s.acquireAI()
	if err != nil {
		return PlanProposal{}, err
	}
	defer finish()
	reservation, ctx, cancel, err := s.beginAI(ctx, userID, proof)
	if err != nil {
		return PlanProposal{}, err
	}
	defer cancel()
	snapshot, changed, err := s.repo.Snapshot(ctx, userID, tripID, 0)
	if err != nil || !changed {
		s.release(ctx, reservation)
		if err != nil {
			return PlanProposal{}, err
		}
		return PlanProposal{}, fault.NotFound
	}
	basePlan := snapshot.CurrentPlan
	baseConfirmed := append([]string{}, snapshot.CurrentConfirmed...)
	if baseProposalID != "" {
		var base *PlanProposal
		for index := range snapshot.Proposals {
			proposal := &snapshot.Proposals[index]
			if proposal.ID == baseProposalID {
				base = proposal
				break
			}
		}
		// A member can only refine their own private draft; another member's
		// draft must not become an input oracle.
		if base == nil || base.AuthorID != userID || base.Status != ProposalAwaitingConfirmation {
			s.release(ctx, reservation)
			return PlanProposal{}, fault.NotFound
		}
		basePlan = base.Plan
		baseConfirmed = append([]string{}, base.ConfirmedAssumptions...)
	}
	output, err := s.assistPlanOutput(ctx, PlanAssistantInput{
		Instruction: instruction, Plan: basePlan,
		ConfirmedAssumptions: baseConfirmed,
		Members:              snapshot.Members, Messages: chronologicalMessages(snapshot.Messages),
		Requirements: snapshot.Requirements, Candidates: snapshot.Candidates,
	})
	if err != nil {
		return PlanProposal{}, err
	}
	if !proposalSizeOK(output.Plan, output.ConfirmedAssumptions) {
		return PlanProposal{}, fmt.Errorf("AI proposal exceeds limits: %w", fault.Unavailable)
	}
	return s.repo.CreateProposal(ctx, userID, tripID, PlanProposal{
		ID: rand.Text(), AuthorID: userID, Status: ProposalAwaitingConfirmation,
		Source: AIProposal, Plan: output.Plan,
		ConfirmedAssumptions: append([]string{}, output.ConfirmedAssumptions...),
		Problems: proposalProblems(snapshot.CurrentPlan, PlanProposal{
			Plan: output.Plan, ConfirmedAssumptions: output.ConfirmedAssumptions,
		}, snapshot.Requirements),
	})
}

const unchangedPlanCorrection = "\n\n上一次输出与基准计划完全相同。请重新检查这次请求，必须实际修改指定的那一处安排。若请求是替换，保留原来的日期和时段，换成一个附近的其他景点；不要原样返回基准计划。"

// A model that echoes the base plan would produce an unpublishable draft, so it
// gets one corrective attempt before the request is reported as unanswered.
func (s *Service) assistPlanOutput(
	ctx context.Context, input PlanAssistantInput,
) (PlanAssistantOutput, error) {
	output, err := s.generator.AssistPlan(ctx, input)
	if err != nil {
		return PlanAssistantOutput{}, err
	}
	if planChanged(input.Plan, output.Plan) {
		return output, nil
	}
	retry := input
	retry.Instruction = strings.TrimSpace(input.Instruction + unchangedPlanCorrection)
	output, err = s.generator.AssistPlan(ctx, retry)
	if err != nil {
		return PlanAssistantOutput{}, err
	}
	if !planChanged(input.Plan, output.Plan) {
		return PlanAssistantOutput{}, fault.Conflict
	}
	return output, nil
}

func planChanged(base, next plan.Draft) bool {
	return len(sharedplan.CompareDrafts(base, next)) != 0
}

func chronologicalMessages(messages []DiscussionMessage) []DiscussionMessage {
	result := make([]DiscussionMessage, len(messages))
	for i, message := range messages {
		result[len(messages)-1-i] = message
	}
	return result
}

func (s *Service) acquireAI() (func(), error) {
	select {
	case s.active <- struct{}{}:
		return func() { <-s.active }, nil
	default:
		return nil, fault.RateLimited
	}
}

func (s *Service) beginAI(
	ctx context.Context, userID string, proof *pow.Proof,
) (usage.Reservation, context.Context, context.CancelFunc, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	if s.pow != nil {
		required, err := s.pow.Required(ctx, pow.PurposeAIDiscussion, userID)
		if err != nil {
			cancel()
			return usage.Reservation{}, ctx, func() {}, err
		}
		if required && proof == nil {
			cancel()
			return usage.Reservation{}, ctx, func() {}, fault.PoWRequired
		}
		if proof != nil {
			if err := s.pow.Verify(ctx, *proof, pow.PurposeAIDiscussion, userID, time.Now()); err != nil {
				cancel()
				return usage.Reservation{}, ctx, func() {}, err
			}
		}
	}
	if s.quota == nil {
		return usage.Reservation{}, ctx, cancel, nil
	}
	reservation, err := s.quota.Reserve(ctx, userID, time.Now())
	if err != nil {
		cancel()
		return usage.Reservation{}, ctx, func() {}, err
	}
	if reservation.ID != "" {
		ctx = usage.WithLimits(ctx, reservation.Config.ModelCalls, reservation.Config.SearchCalls)
	}
	return reservation, ctx, cancel, nil
}

func (s *Service) release(ctx context.Context, reservation usage.Reservation) {
	if reservation.ID != "" && s.quota != nil {
		_ = s.quota.Release(ctx, reservation.ID)
	}
}
