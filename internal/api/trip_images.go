package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/tripimages"
	"github.com/gin-gonic/gin"
)

type tripImageResponse struct {
	SubjectKey    string `json:"subject_key"`
	Kind          string `json:"kind"`
	Fingerprint   string `json:"fingerprint"`
	ImageURL      string `json:"image_url"`
	SourcePageURL string `json:"source_page_url"`
	Source        string `json:"source"`
	Author        string `json:"author"`
	License       string `json:"license"`
	LicenseURL    string `json:"license_url"`
	Title         string `json:"title"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	Verified      bool   `json:"verified"`
	QueryText     string `json:"query_text"`
}

type resolveImageRequest struct {
	Kind        string       `json:"kind"`
	Fingerprint string       `json:"fingerprint"`
	Country     string       `json:"country"`
	Queries     []imageQuery `json:"queries"`
}

type imageQuery struct {
	Text       string `json:"text"`
	LocalQuery string `json:"local_query"`
	City       string `json:"city"`
}

func registerTripImages(private *gin.RouterGroup, router *gin.Engine, deps Dependencies) {
	if deps.TripImages == nil || deps.Trips == nil {
		return
	}
	private.GET("/trips/:id/images", func(c *gin.Context) {
		if !accessibleTrip(c, deps) {
			return
		}
		images, err := deps.TripImages.List(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		response := make([]tripImageResponse, 0, len(images))
		for _, image := range images {
			if image.InvalidatedAt == nil {
				response = append(response, contractTripImage(image))
			}
		}
		c.JSON(http.StatusOK, gin.H{"images": response})
	})
	private.PUT("/trips/:id/images/:key", func(c *gin.Context) {
		if deps.RateWindows != nil {
			if err := deps.RateWindows.Take(c.Request.Context(), "trip_images", owner(c), time.Now(), 120); err != nil {
				respondError(c, deps, err)
				return
			}
		}
		if !accessibleTrip(c, deps) {
			return
		}
		var input resolveImageRequest
		if !decode(c, &input) {
			return
		}
		queries := make([]tripimages.Query, 0, len(input.Queries))
		for _, query := range input.Queries {
			queries = append(queries, tripimages.Query{Text: query.Text, LocalQuery: query.LocalQuery, City: query.City})
		}
		image, err := deps.TripImages.Resolve(c.Request.Context(), owner(c), c.Param("id"), tripimages.Input{
			SubjectKey: c.Param("key"), Kind: input.Kind, Fingerprint: input.Fingerprint,
			Country: input.Country, Queries: queries,
		})
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(http.StatusOK, contractTripImage(image))
	})
	router.GET("/trip-images/:id", func(c *gin.Context) {
		data, contentType, redirect, err := deps.TripImages.Content(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		if redirect != "" {
			c.Header("Cache-Control", "no-store")
			c.Redirect(http.StatusFound, redirect)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400, immutable")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, contentType, data)
	})
}

func contractTripImage(image tripimages.Image) tripImageResponse {
	imageURL := ""
	if strings.TrimSpace(image.PublicID) != "" {
		imageURL = "/trip-images/" + image.PublicID
	}
	return tripImageResponse{
		SubjectKey: image.SubjectKey, Kind: image.Kind, Fingerprint: image.Fingerprint, ImageURL: imageURL,
		SourcePageURL: image.SourcePageURL, Source: image.Provider, Author: image.Author,
		License: image.License, LicenseURL: image.LicenseURL, Title: image.Title,
		Width: image.Width, Height: image.Height, Verified: image.Verified, QueryText: image.QueryText,
	}
}
