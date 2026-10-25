package api

import (
	"fmt"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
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
}
