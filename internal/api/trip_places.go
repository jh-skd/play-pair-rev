package api

import (
	"net/http"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/tripplaces"
	"github.com/gin-gonic/gin"
)

type tripPlaceResponse struct {
	SubjectKey  string              `json:"subject_key"`
	Label       string              `json:"label"`
	Kind        string              `json:"kind"`
	PlaceID     string              `json:"place_id"`
	Name        string              `json:"name"`
	Address     string              `json:"address"`
	Source      string              `json:"source"`
	CountryCode string              `json:"country_code"`
	Coordinate  *coordinateResponse `json:"coordinate"`
	Precision   string              `json:"precision"`
	Confirmed   bool                `json:"confirmed"`
	ResolvedAt  time.Time           `json:"resolved_at"`
}

type resolvePlaceRequest struct {
	Label        string              `json:"label"`
	Kind         string              `json:"kind"`
	City         string              `json:"city"`
	Country      string              `json:"country"`
	Fingerprint  string              `json:"fingerprint"`
	Destinations []string            `json:"destinations"`
	Anchors      []coordinateRequest `json:"anchors"`
	Force        bool                `json:"force"`
	Manual       *manualPlaceRequest `json:"manual"`
}

type coordinateRequest struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type manualPlaceRequest struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Address     string            `json:"address"`
	Source      string            `json:"source"`
	CountryCode string            `json:"country_code"`
	Coordinate  coordinateRequest `json:"coordinate"`
}

func registerTripPlaces(private *gin.RouterGroup, deps Dependencies) {
	if deps.TripPlaces == nil || deps.Trips == nil {
		return
	}
	private.GET("/trips/:id/places", func(c *gin.Context) {
		if !accessibleTrip(c, deps) {
			return
		}
		places, err := deps.TripPlaces.List(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		response := make([]tripPlaceResponse, 0, len(places))
		for _, place := range places {
			response = append(response, contractTripPlace(place))
		}
		c.JSON(http.StatusOK, gin.H{"places": response})
	})
	private.PUT("/trips/:id/places/:key", func(c *gin.Context) {
		if deps.RateWindows != nil {
			if err := deps.RateWindows.Take(c.Request.Context(), "trip_places", owner(c), time.Now(), 240); err != nil {
				respondError(c, deps, err)
				return
			}
		}
		if !accessibleTrip(c, deps) {
			return
		}
		var input resolvePlaceRequest
		if !decode(c, &input) {
			return
		}
		anchors, ok := coordinatesOf(input.Anchors)
		if !ok {
			respondError(c, deps, fault.Invalid)
			return
		}
		place, err := deps.TripPlaces.Resolve(c.Request.Context(), owner(c), c.Param("id"), tripplaces.Input{
			SubjectKey: c.Param("key"), Label: input.Label, Kind: input.Kind, City: input.City,
			Country: input.Country, Fingerprint: input.Fingerprint, Destinations: input.Destinations,
			Anchors: anchors, Force: input.Force, Manual: manualOf(input.Manual),
		})
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(http.StatusOK, contractTripPlace(place))
	})
}

func accessibleTrip(c *gin.Context, deps Dependencies) bool {
	if _, err := deps.Trips.Get(c.Request.Context(), owner(c), c.Param("id")); err != nil {
		respondError(c, deps, err)
		return false
	}
	return true
}

func coordinatesOf(values []coordinateRequest) ([]geo.Coordinate, bool) {
	result := make([]geo.Coordinate, 0, len(values))
	for _, value := range values {
		if !value.valid() {
			return nil, false
		}
		result = append(result, geo.Coordinate{Latitude: value.Latitude, Longitude: value.Longitude})
	}
	return result, true
}

func (value coordinateRequest) valid() bool {
	point := geo.Coordinate{Latitude: value.Latitude, Longitude: value.Longitude}
	return point.ValidGlobal()
}

func manualOf(value *manualPlaceRequest) *tripplaces.ManualPlace {
	if value == nil {
		return nil
	}
	if !value.Coordinate.valid() {
		return &tripplaces.ManualPlace{}
	}
	return &tripplaces.ManualPlace{
		ID: value.ID, Name: value.Name, Address: value.Address, Source: value.Source,
		CountryCode: value.CountryCode,
		Coordinate:  geo.Coordinate{Latitude: value.Coordinate.Latitude, Longitude: value.Coordinate.Longitude},
	}
}

func contractTripPlace(place tripplaces.Place) tripPlaceResponse {
	response := tripPlaceResponse{
		SubjectKey: place.SubjectKey, Label: place.Label, Kind: place.Kind, PlaceID: place.PlaceID,
		Name: place.Name, Address: place.Address, Source: place.Source, CountryCode: place.CountryCode,
		Precision: place.Precision, Confirmed: place.ConfirmedBy != "", ResolvedAt: place.ResolvedAt,
	}
	if place.Latitude != nil && place.Longitude != nil && place.Precision != "unresolved" {
		response.Coordinate = &coordinateResponse{Latitude: *place.Latitude, Longitude: *place.Longitude}
	}
	return response
}
