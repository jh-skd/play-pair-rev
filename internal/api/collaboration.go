package api

import (
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/gin-gonic/gin"
)

func registerCollaboration(private *gin.RouterGroup, deps Dependencies) {
	if deps.Collaboration == nil {
		return
	}

	private.POST("/trips/:id/invitations", func(c *gin.Context) {
		if !decodeEmptyRequest(c, deps) {
			return
		}

		result, err := deps.Collaboration.Create(
			c.Request.Context(),
			owner(c),
			c.Param("id"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(201, contractCreatedInvitation(result))
	})

	private.POST("/invitations/:token/accept", func(c *gin.Context) {
		if !decodeEmptyRequest(c, deps) {
			return
		}

		tripID, err := deps.Collaboration.Accept(
			c.Request.Context(),
			owner(c),
			c.Param("token"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}

		c.JSON(200, generated.AcceptInvitationResponse{
			TripId: tripID,
		})
	})
	private.DELETE("/trips/:id/invitations/:invitation_id", func(c *gin.Context) {
		err := deps.Collaboration.Revoke(
			c.Request.Context(),
			owner(c),
			c.Param("id"),
			c.Param("invitation_id"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}

		c.Status(204)
	})
}

func registerCollaborationPreview(router *gin.Engine, deps Dependencies) {
	if deps.Collaboration == nil {
		return
	}

	router.GET("/invitations/:token", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")

		result, err := deps.Collaboration.Preview(
			c.Request.Context(),
			c.Param("token"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractInvitationPreview(result))
	})
}

func decodeEmptyRequest(c *gin.Context, deps Dependencies) bool {
	var input map[string]any
	if !decode(c, &input) {
		return false
	}
	if input == nil {
		respondError(c, deps, fault.Invalid)
		return false
	}
	if len(input) != 0 {
		c.AbortWithStatusJSON(400, generated.ErrorResponse{
			Error: generated.ErrorResponseError("invalid_json"),
		})
		return false
	}
	return true
}
