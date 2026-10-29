package api

import (
	"fmt"
	"strconv"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/gin-gonic/gin"
)

func registerSharedPlans(private *gin.RouterGroup, deps Dependencies) {
	if deps.SharedPlans == nil {
		return
	}
	document, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Errorf("load shared plan contract: %w", err))
	}
	ref := document.Components.Schemas["SaveSharedPlanRequest"]
	if ref == nil || ref.Value == nil {
		panic("missing SaveSharedPlanRequest contract")
	}
	saveSchema := ref.Value

	private.GET("/trips/:id/shared-plan", func(c *gin.Context) {
		result, err := deps.SharedPlans.Get(
			c.Request.Context(),
			owner(c),
			c.Param("id"),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}

		c.JSON(200, contractSharedPlan(result))
	})
	private.GET("/trips/:id/shared-plan/history", func(c *gin.Context) {
		limit, err := strconv.ParseInt(c.DefaultQuery("limit", "20"), 10, 32)
		before, other := strconv.ParseInt(c.DefaultQuery("before_revision", "0"), 10, 64)
		if err != nil || other != nil {
			respondError(c, deps, fault.Invalid)
			return
		}
		result, err := deps.SharedPlans.History(
			c.Request.Context(),
			owner(c),
			c.Param("id"),
			int32(limit),
			before,
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}

		revisions := make([]generated.SharedPlan, 0, len(result))
		for _, state := range result {
			revisions = append(revisions, contractSharedPlan(state))
		}
		c.JSON(200, generated.SharedPlanHistory{Revisions: revisions})
	})
	private.PUT("/trips/:id/shared-plan", func(c *gin.Context) {
		input, ok := decodeSharedPlanRequest(c, deps, saveSchema)
		if !ok {
			return
		}

		result, err := deps.SharedPlans.Save(
			c.Request.Context(),
			owner(c),
			c.Param("id"),
			sharedPlanInput(*input),
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}

		c.JSON(200, contractSharedPlan(result))
	})
	private.GET("/trips/:id/shared-plan/compare", func(c *gin.Context) {
		from, err := strconv.ParseInt(c.Query("from_revision"), 10, 64)
		to, other := strconv.ParseInt(c.Query("to_revision"), 10, 64)
		if err != nil || other != nil {
			respondError(c, deps, fault.Invalid)
			return
		}
		result, err := deps.SharedPlans.Compare(
			c.Request.Context(), owner(c), c.Param("id"), from, to,
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractComparison(result))
	})
	private.POST("/trips/:id/shared-plan/revert", func(c *gin.Context) {
		var input generated.RevertSharedPlanRequest
		if !decode(c, &input) {
			return
		}
		result, err := deps.SharedPlans.Revert(
			c.Request.Context(), owner(c), c.Param("id"), input.Revision, input.TargetRevision,
		)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractSharedPlan(result))
	})
}
