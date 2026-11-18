package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/gin-gonic/gin"
)

func registerGlobalPlaces(private *gin.RouterGroup, deps Dependencies) {
	if deps.Places == nil {
		return
	}
	private.GET("/places/global", func(c *gin.Context) {
		if deps.RateWindows != nil {
			// One map view resolves destination context plus up to a dozen name
			// variants per stop; a 24-stop itinerary needs a bounded map budget.
			if err := deps.RateWindows.Take(c.Request.Context(), "places_global", owner(c), time.Now(), 300); err != nil {
				respondError(c, deps, err)
				return
			}
		}
		limit := 5
		if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil {
				respondError(c, deps, fault.Invalid)
				return
			}
			limit = value
		}
		result, err := deps.Places.Search(c.Request.Context(), c.Query("query"), c.Query("city"), c.Query("country"), limit)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		places := make([]globalPlace, 0, len(result))
		for _, place := range result {
			places = append(places, globalPlace{
				Id: place.ID, Name: place.Name, Address: place.Address,
				Coordinate:  coordinateResponse{Longitude: place.Coordinate.Longitude, Latitude: place.Coordinate.Latitude},
				CountryCode: place.CountryCode, Source: place.Source,
			})
		}
		c.JSON(http.StatusOK, gin.H{"places": places})
	})
}

type coordinateResponse struct {
	Longitude float64 `json:"longitude"`
	Latitude  float64 `json:"latitude"`
}

type globalPlace struct {
	Id          string             `json:"id"`
	Name        string             `json:"name"`
	Address     string             `json:"address"`
	Coordinate  coordinateResponse `json:"coordinate"`
	CountryCode string             `json:"country_code"`
	Source      string             `json:"source"`
}
