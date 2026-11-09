package api

import (
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/gin-gonic/gin"
)

func registerPlanning(private *gin.RouterGroup, deps Dependencies) {
	if deps.Planning == nil {
		return
	}
	confirmationSchema := planRequestSchema("ConfirmTodosRequest")
	private.GET("/trips/:id/planning", func(c *gin.Context) {
		state, err := deps.Planning.Get(c.Request.Context(), owner(c), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractPlanning(state))
	})
	private.POST("/trips/:id/messages", func(c *gin.Context) {
		var input generated.DiscussRequest
		if !decode(c, &input) {
			return
		}
		var proof *pow.Proof
		if input.Pow != nil {
			proof = &pow.Proof{Nonce: input.Pow.Nonce, Solution: input.Pow.Solution}
		}
		state, err := deps.Planning.Discuss(c.Request.Context(), owner(c), c.Param("id"), input.Revision, input.Message, proof)
		if err != nil {
			respondDiscussionError(c, deps, state, err)
			return
		}
		c.JSON(200, contractPlanning(state))
	})
	private.PUT("/trips/:id/todos/confirmations", func(c *gin.Context) {
		input, ok := decodePlanRequest[generated.ConfirmTodosRequest](c, deps, confirmationSchema)
		if !ok {
			return
		}
		state, err := deps.Planning.Confirm(c.Request.Context(), owner(c), c.Param("id"), input.Revision, input.TodoIds)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractPlanning(state))
	})
	private.POST("/trips/:id/plan", func(c *gin.Context) {
		var input generated.PublishPlanRequest
		if !decode(c, &input) {
			return
		}
		state, err := deps.Planning.Publish(c.Request.Context(), owner(c), c.Param("id"), input.Revision)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractVersion(state.Published))
	})
	private.GET("/trips/:id/plan", func(c *gin.Context) {
		state, err := deps.Planning.Get(c.Request.Context(), owner(c), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		if state.Published == nil {
			respondError(c, deps, fault.NotFound)
			return
		}
		c.JSON(200, contractVersion(state.Published))
	})
}
