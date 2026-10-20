package api

import (
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/gin-gonic/gin"
)

func registerPlanning(private *gin.RouterGroup, deps Dependencies) {
	if deps.Planning == nil {
		return
	}
	private.GET("/trips/:id/planning", func(c *gin.Context) {
		state, err := deps.Planning.Get(c.Request.Context(), owner(c), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, state)
	})
	private.POST("/trips/:id/messages", func(c *gin.Context) {
		var input struct {
			Revision int64  `json:"revision"`
			Message  string `json:"message"`
		}
		if !decode(c, &input) {
			return
		}
		state, err := deps.Planning.Discuss(c.Request.Context(), owner(c), c.Param("id"), input.Revision, input.Message)
		if err != nil {
			if state.Revision > 0 {
				respondDiscussionError(c, deps, state, err)
				return
			}
			respondError(c, deps, err)
			return
		}
		c.JSON(200, state)
	})
	private.PUT("/trips/:id/assumptions", func(c *gin.Context) {
		var input struct {
			Revision int64    `json:"revision"`
			IDs      []string `json:"assumption_ids"`
		}
		if !decode(c, &input) {
			return
		}
		state, err := deps.Planning.Confirm(c.Request.Context(), owner(c), c.Param("id"), input.Revision, input.IDs)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, state)
	})
	private.POST("/trips/:id/plan", func(c *gin.Context) {
		var input struct {
			Revision int64 `json:"revision"`
		}
		if !decode(c, &input) {
			return
		}
		state, err := deps.Planning.Publish(c.Request.Context(), owner(c), c.Param("id"), input.Revision)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, state.Published)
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
		c.JSON(200, state.Published)
	})
}
