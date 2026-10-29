package negotiation

import (
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

type ReferenceType string

const (
	CandidateReference ReferenceType = "candidate"
	ProposalReference  ReferenceType = "proposal"
	RevisionReference  ReferenceType = "revision"
)

type Reference struct {
	Type ReferenceType `json:"type"`
	ID   string        `json:"id"`
}

type DiscussionRole string

const (
	MemberMessage DiscussionRole = "member"
	AIMessage     DiscussionRole = "ai"
)

type DiscussionMessage struct {
	ID        string         `json:"id"`
	Sequence  int64          `json:"sequence"`
	Role      DiscussionRole `json:"role"`
	AuthorID  string         `json:"author_id,omitempty"`
	Content   string         `json:"content"`
	Reference *Reference     `json:"reference,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

type PositionTargetType string

const (
	CandidateTarget PositionTargetType = "candidate"
	ProposalTarget  PositionTargetType = "proposal"
)

type MemberPosition struct {
	MemberID   string
	TargetType PositionTargetType
	TargetID   string
	Stance     Stance
	UpdatedAt  time.Time
}

type TargetPositionSummary struct {
	TargetType PositionTargetType
	TargetID   string
	Supporters []string
	Opposers   []string
	Undeclared []string
}

type CandidateStatus string

const (
	CandidateSuggested CandidateStatus = "suggested"
	CandidateResolved  CandidateStatus = "resolved"
	CandidateRejected  CandidateStatus = "rejected"
)

type Candidate struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Status           CandidateStatus `json:"status"`
	SourceMessageIDs []string        `json:"source_message_ids"`
	CreatedBy        string          `json:"created_by"`
	Place            *geo.Place      `json:"place,omitempty"`
	ResolvedBy       string          `json:"resolved_by,omitempty"`
	Reason           string          `json:"reason,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	ResolvedAt       *time.Time      `json:"resolved_at,omitempty"`
}

type ProposalStatus string

const (
	ProposalAwaitingConfirmation ProposalStatus = "awaiting_confirmation"
	ProposalPending              ProposalStatus = "pending"
	ProposalApplied              ProposalStatus = "applied"
	ProposalWithdrawn            ProposalStatus = "withdrawn"
)

type ProposalSource string

const (
	MemberProposal ProposalSource = "member"
	AIProposal     ProposalSource = "ai"
)

type PlanProposal struct {
	ID                   string
	AuthorID             string
	Status               ProposalStatus
	Source               ProposalSource
	Plan                 plan.Draft
	ConfirmedAssumptions []string
	Problems             []string
	AppliedRevision      int64
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type AITask string

const (
	AISummary       AITask = "summary"
	AIAnswer        AITask = "answer"
	AIRecommend     AITask = "recommend"
	AIExtractPlaces AITask = "extract_places"
)

type AICallStatus string

const (
	AIPending   AICallStatus = "pending"
	AISucceeded AICallStatus = "succeeded"
	AIFailed    AICallStatus = "failed"
)

type AICall struct {
	ID              string
	Task            AITask
	Status          AICallStatus
	RequesterID     string
	PromptMessageID string
	ReplyMessageID  string
	FailureCode     string
	CreatedAt       time.Time
	CompletedAt     *time.Time
}

type Snapshot struct {
	TripID            string
	Cursor            int64
	CurrentRevision   int64
	CurrentPlan       plan.Draft
	CurrentConfirmed  []string
	PlanBlocked       bool
	Problems          []string
	Members           []Member
	Messages          []DiscussionMessage
	AICalls           []AICall
	Requirements      []Requirement
	Candidates        []Candidate
	Proposals         []PlanProposal
	Positions         []MemberPosition
	PositionSummaries []TargetPositionSummary
}

type CreateRequirementInput struct {
	Strength   Strength
	Text       string
	Constraint *Constraint
}

type SetPositionInput struct {
	TargetType PositionTargetType
	TargetID   string
	Stance     Stance
}

type CreateCandidateInput struct {
	Name             string
	SourceMessageIDs []string
}

type ResolveCandidateInput struct {
	Outcome string
	PlaceID string
	Reason  string
}

type CreateProposalInput struct {
	Plan                 plan.Draft
	ConfirmedAssumptions []string
}

type AIRequest struct {
	Task         AITask              `json:"task"`
	Prompt       string              `json:"prompt"`
	Plan         plan.Draft          `json:"plan"`
	Members      []Member            `json:"members"`
	Messages     []DiscussionMessage `json:"messages"`
	Requirements []Requirement       `json:"requirements"`
	Candidates   []Candidate         `json:"candidates"`
}

type ExtractedCandidate struct {
	Name             string   `json:"name"`
	SourceMessageIDs []string `json:"source_message_ids"`
}

type DiscussionOutput struct {
	Reply      string               `json:"reply"`
	Candidates []ExtractedCandidate `json:"candidates"`
}

type PlanAssistantInput struct {
	Instruction          string              `json:"instruction"`
	Plan                 plan.Draft          `json:"plan"`
	ConfirmedAssumptions []string            `json:"confirmed_assumptions"`
	Members              []Member            `json:"members"`
	Messages             []DiscussionMessage `json:"messages"`
	Requirements         []Requirement       `json:"requirements"`
	Candidates           []Candidate         `json:"candidates"`
}

type PlanAssistantOutput struct {
	Plan                 plan.Draft `json:"plan"`
	ConfirmedAssumptions []string   `json:"confirmed_assumptions"`
}
