package api

import (
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/gin-gonic/gin"
)

func registerGeo(private *gin.RouterGroup, deps Dependencies) {
	if deps.Geo == nil {
		return
	}
	limit := func(c *gin.Context, scope string, allowance int) bool {
		if deps.RateWindows == nil {
			return true
		}
		if err := deps.RateWindows.Take(c.Request.Context(), scope, owner(c), time.Now(), allowance); err != nil {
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
		if !limit(c, "geo", 10) {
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
		if !limit(c, "geo", 10) {
			return
		}
		route, err := deps.Geo.Walk(c.Request.Context(), request.Origin, request.Destination)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, route)
	})
	private.POST("/maps/static", func(c *gin.Context) {
		var input generated.StaticMapRequest
		if !decode(c, &input) {
			return
		}
		request, valid := staticMapRequest(input)
		if !valid || !request.Valid() {
			respondError(c, deps, fault.Invalid)
			return
		}
		if !limit(c, "geo_static_map", 30) {
			return
		}
		image, err := deps.Geo.StaticMap(c.Request.Context(), request)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(200, "image/png", image.Data)
	})
}

func staticMapRequest(input generated.StaticMapRequest) (geo.MapRequest, bool) {
	request := geo.MapRequest{
		Center: geo.Coordinate{
			Longitude: input.Center.Longitude,
			Latitude:  input.Center.Latitude,
		},
		Zoom:   input.Zoom,
		Width:  input.Width,
		Height: input.Height,
	}
	if input.Markers == nil {
		return request, true
	}
	request.Markers = make([]geo.MapMarker, 0, len(*input.Markers))
	for _, marker := range *input.Markers {
		label := ""
		if marker.Label != nil {
			if *marker.Label == "" {
				return geo.MapRequest{}, false
			}
			label = *marker.Label
		}
		request.Markers = append(request.Markers, geo.MapMarker{
			Coordinate: geo.Coordinate{
				Longitude: marker.Coordinate.Longitude,
				Latitude:  marker.Coordinate.Latitude,
			},
			Label: label,
		})
	}
	return request, true
}
