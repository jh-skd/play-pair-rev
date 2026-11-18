package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/media"
	"github.com/gin-gonic/gin"
)

type mediaImage struct {
	ID            string `json:"id"`
	ImageURL      string `json:"image_url"`
	SourcePageURL string `json:"source_page_url"`
	Source        string `json:"source"`
	MatchKind     string `json:"match_kind"`
	Author        string `json:"author"`
	License       string `json:"license"`
	LicenseURL    string `json:"license_url"`
	Title         string `json:"title"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	Verified      bool   `json:"verified"`
}

func registerMedia(router *gin.Engine, private *gin.RouterGroup, deps Dependencies) {
	if deps.Media == nil {
		return
	}
	private.GET("/media/images", func(c *gin.Context) {
		if deps.RateWindows != nil {
			if err := deps.RateWindows.Take(c.Request.Context(), "media_images", owner(c), time.Now(), 120); err != nil {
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
		query := media.Query{
			Text: c.Query("query"), Kind: media.Kind(c.DefaultQuery("kind", string(media.KindPlace))), Limit: limit,
			City: c.Query("city"), Country: c.Query("country"), LocalQuery: c.Query("local_query"), PlaceID: c.Query("place_id"),
		}
		if raw := strings.TrimSpace(c.Query("latitude")); raw != "" {
			value, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				respondError(c, deps, fault.Invalid)
				return
			}
			query.Latitude = &value
		}
		if raw := strings.TrimSpace(c.Query("longitude")); raw != "" {
			value, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				respondError(c, deps, fault.Invalid)
				return
			}
			query.Longitude = &value
		}
		// Stock image tags are usually English. Resolve the local name through
		// the same global geocoder so an unlisted small town is not left blank.
		if query.LocalQuery == "" && deps.Places != nil && hasCJK(query.Text) {
			if localizer, ok := deps.Places.(interface {
				Localize(context.Context, string, string, string) (string, error)
			}); ok {
				if english, err := localizer.Localize(c.Request.Context(), query.Text, query.City, query.Country); err == nil {
					if english != "" && !hasCJK(english) {
						query.LocalQuery = english
					}
				}
			}
		}
		items, err := deps.Media.Search(c.Request.Context(), query)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		images := make([]mediaImage, 0, len(items))
		for _, item := range items {
			images = append(images, mediaImage{
				ID: item.ID, ImageURL: item.ImagePath, SourcePageURL: item.SourcePageURL,
				Source: item.Source, MatchKind: string(item.MatchKind), Author: item.Author,
				License: item.License, LicenseURL: item.LicenseURL, Title: item.Title,
				Width: item.Width, Height: item.Height, Verified: item.Verified,
			})
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"images": images})
	})
	router.GET("/media/images/:id", func(c *gin.Context) {
		data, contentType, err := deps.Media.Content(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("Cache-Control", "public, max-age=600")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, contentType, data)
	})
}

func hasCJK(value string) bool {
	for _, char := range value {
		if unicode.Is(unicode.Han, char) {
			return true
		}
	}
	return false
}
