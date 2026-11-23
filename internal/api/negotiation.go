package api

import (
	"strconv"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/gin-gonic/gin"
)

func registerNegotiation(private *gin.RouterGroup, deps Dependencies) {
	if deps.Negotiation == nil {
		return
	}
	private.GET("/trips/:id/negotiation", func(c *gin.Context) {
		after, err := strconv.ParseInt(c.DefaultQuery("after_cursor", "0"), 10, 64)
		if err != nil {
			respondError(c, deps, fault.Invalid)
			return
		}
		snapshot, changed, err := deps.Negotiation.Snapshot(
			c.Request.Context(), owner(c), c.Param("id"), after,
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		if !changed {
			c.Status(204)
			return
		}
		c.JSON(200, contractNegotiationSnapshot(snapshot))
	})
	private.GET("/trips/:id/discussion", func(c *gin.Context) {
		limit, first := strconv.ParseInt(c.DefaultQuery("limit", "30"), 10, 32)
		before, second := strconv.ParseInt(c.DefaultQuery("before_sequence", "0"), 10, 64)
		if first != nil || second != nil {
			respondError(c, deps, fault.Invalid)
			return
		}
		messages, err := deps.Negotiation.Messages(
			c.Request.Context(), owner(c), c.Param("id"), int32(limit), before,
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		result := make([]generated.DiscussionMessage, 0, len(messages))
		for _, message := range messages {
			result = append(result, contractDiscussionMessage(message))
		}
		c.JSON(200, generated.DiscussionMessageList{Messages: result})
	})
	private.POST("/trips/:id/discussion/messages", func(c *gin.Context) {
		var input generated.CreateDiscussionMessageRequest
		if !decode(c, &input) {
			return
		}
		reference, ok := discussionReference(input.ReferenceType, input.ReferenceId)
		if !ok {
			respondError(c, deps, fault.Invalid)
			return
		}
		message, err := deps.Negotiation.CreateMessage(
			c.Request.Context(), owner(c), c.Param("id"), input.Content, reference,
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(201, contractDiscussionMessage(message))
	})
	private.POST("/trips/:id/discussion/ai", func(c *gin.Context) {
		var input generated.DiscussionAIRequest
		if !decode(c, &input) {
			return
		}
		call, err := deps.Negotiation.DiscussAI(
			c.Request.Context(), owner(c), c.Param("id"),
			negotiation.AITask(input.Task), input.Prompt, proofInput(input.Pow),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractAICall(call))
	})
	private.POST("/trips/:id/requirements", func(c *gin.Context) {
		var input generated.CreateRequirementRequest
		if !decode(c, &input) {
			return
		}
		constraint := requirementConstraint(input.Constraint)
		requirement, err := deps.Negotiation.CreateRequirement(
			c.Request.Context(), owner(c), c.Param("id"),
			negotiation.CreateRequirementInput{
				Strength: negotiation.Strength(input.Strength), Text: input.Text,
				Constraint: constraint,
			},
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(201, contractRequirement(requirement))
	})
	private.DELETE("/trips/:id/requirements/:requirement_id", func(c *gin.Context) {
		err := deps.Negotiation.WithdrawRequirement(
			c.Request.Context(), owner(c), c.Param("id"), c.Param("requirement_id"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Status(204)
	})
	private.PUT("/trips/:id/positions", func(c *gin.Context) {
		var input generated.SetPositionRequest
		if !decode(c, &input) {
			return
		}
		position, err := deps.Negotiation.SetPosition(
			c.Request.Context(), owner(c), c.Param("id"),
			negotiation.SetPositionInput{
				TargetType: negotiation.PositionTargetType(input.TargetType),
				TargetID:   input.TargetId,
				Stance:     negotiation.Stance(input.Stance),
			},
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractPosition(position))
	})
	private.POST("/trips/:id/candidates", func(c *gin.Context) {
		var input generated.CreateCandidateRequest
		if !decode(c, &input) {
			return
		}
		candidate, err := deps.Negotiation.CreateCandidate(
			c.Request.Context(), owner(c), c.Param("id"),
			negotiation.CreateCandidateInput{
				Name: input.Name, SourceMessageIDs: input.SourceMessageIds,
			},
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(201, contractCandidate(candidate))
	})
	private.PUT("/trips/:id/candidates/:candidate_id", func(c *gin.Context) {
		var input generated.ResolveCandidateRequest
		if !decode(c, &input) {
			return
		}
		placeID, reason := "", ""
		if input.PlaceId != nil {
			placeID = *input.PlaceId
		}
		if input.Reason != nil {
			reason = *input.Reason
		}
		candidate, err := deps.Negotiation.ResolveCandidate(
			c.Request.Context(), owner(c), c.Param("id"), c.Param("candidate_id"),
			negotiation.ResolveCandidateInput{
				Outcome: string(input.Outcome), PlaceID: placeID, Reason: reason,
			},
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractCandidate(candidate))
	})
	private.POST("/trips/:id/assistant/plan", func(c *gin.Context) {
		var input generated.PlanAssistantRequest
		if !decode(c, &input) {
			return
		}
		baseProposalID := ""
		if input.BaseProposalId != nil {
			baseProposalID = *input.BaseProposalId
		}
		proposal, err := deps.Negotiation.AssistPlan(
			c.Request.Context(), owner(c), c.Param("id"), input.Instruction, baseProposalID, proofInput(input.Pow),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractProposal(proposal))
	})
	private.POST("/trips/:id/plan-proposals", func(c *gin.Context) {
		var input generated.CreatePlanProposalRequest
		if !decode(c, &input) {
			return
		}
		proposal, err := deps.Negotiation.CreateProposal(
			c.Request.Context(), owner(c), c.Param("id"),
			negotiation.CreateProposalInput{
				Plan: planDraftInput(input.Plan), ConfirmedAssumptions: input.ConfirmedAssumptions,
			},
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(201, contractProposal(proposal))
	})
	private.POST("/trips/:id/plan-proposals/:proposal_id/confirm", func(c *gin.Context) {
		if !decodeEmptyRequest(c, deps) {
			return
		}
		proposal, err := deps.Negotiation.ConfirmProposal(
			c.Request.Context(), owner(c), c.Param("id"), c.Param("proposal_id"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractProposal(proposal))
	})
	private.POST("/trips/:id/plan-proposals/:proposal_id/apply", func(c *gin.Context) {
		var input generated.ApplyPlanProposalRequest
		if !decode(c, &input) {
			return
		}
		if input.Revision < 1 {
			respondError(c, deps, fault.Invalid)
			return
		}
		applied, err := deps.Negotiation.ApplyProposal(
			c.Request.Context(), owner(c), c.Param("id"), c.Param("proposal_id"), input.Revision,
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractSharedPlan(sharedplan.State{
			TripID: c.Param("id"), Revision: applied.AppliedRevision,
			Plan: applied.Plan, Confirmed: applied.ConfirmedAssumptions,
			EditorID: applied.AuthorID, UpdatedAt: applied.UpdatedAt,
		}))
	})
	private.POST("/trips/:id/plan-proposals/:proposal_id/withdraw", func(c *gin.Context) {
		if !decodeEmptyRequest(c, deps) {
			return
		}
		err := deps.Negotiation.WithdrawProposal(
			c.Request.Context(), owner(c), c.Param("id"), c.Param("proposal_id"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Status(204)
	})
}

func discussionReference(
	referenceType *generated.DiscussionReferenceType, referenceID *string,
) (*negotiation.Reference, bool) {
	if referenceType == nil && referenceID == nil {
		return nil, true
	}
	if referenceType == nil || referenceID == nil || *referenceID == "" {
		return nil, false
	}
	return &negotiation.Reference{
		Type: negotiation.ReferenceType(*referenceType), ID: *referenceID,
	}, true
}

func requirementConstraint(value *generated.MemberConstraint) *negotiation.Constraint {
	if value == nil {
		return nil
	}
	constraint := &negotiation.Constraint{
		Kind: negotiation.ConstraintKind(value.Kind), AmountMinor: value.AmountMinor,
	}
	if value.Value != nil {
		constraint.Value = *value.Value
	}
	return constraint
}

func proofInput(value *generated.PoWProof) *pow.Proof {
	if value == nil {
		return nil
	}
	return &pow.Proof{Nonce: value.Nonce, Solution: value.Solution}
}
