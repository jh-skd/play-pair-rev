package api

import (
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/gin-gonic/gin"
)

func registerGeo(private *gin.RouterGroup, deps Dependencies) {
	if deps.Geo == nil {
		return
	}
	limit := func(c *gin.Context) bool {
		if deps.RateWindows == nil {
			return true
		}
		if err := deps.RateWindows.Take(c.Request.Context(), "geo", owner(c), time.Now(), 10); err != nil {
			respondError(c, deps, err)
			return false
		}
		return true
	}
	private.GET("/places", func(c *gin.Context) {
		query, city := c.Query("query"), c.Query("city")
		if query == "" || city == "" {
			respondError(c, deps, fault.Invalid)
			return
		}
		if !limit(c) {
			return
		}
		places, err := deps.Geo.Search(c.Request.Context(), query, city)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, gin.H{"places": places})
	})
	private.POST("/routes/walking", func(c *gin.Context) {
		var request struct {
			Origin      geo.Coordinate `json:"origin"`
			Destination geo.Coordinate `json:"destination"`
		}
		if !decode(c, &request) {
			return
		}
		if !request.Origin.Valid() || !request.Destination.Valid() || request.Origin == request.Destination {
			respondError(c, deps, fault.Invalid)
			return
		}
		if !limit(c) {
			return
		}
		route, err := deps.Geo.Walk(c.Request.Context(), request.Origin, request.Destination)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, route)
	})
}
