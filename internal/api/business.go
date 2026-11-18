package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/gin-gonic/gin"
)

func allowedMethods(routes gin.RoutesInfo, path string) string {
	methods := []string{}
	for _, route := range routes {
		a, b := strings.Split(route.Path, "/"), strings.Split(path, "/")
		if len(a) != len(b) {
			continue
		}
		match := true
		for i := range a {
			if !strings.HasPrefix(a[i], ":") && a[i] != b[i] {
				match = false
			}
		}
		if match {
			methods = append(methods, route.Method)
		}
	}
	sort.Strings(methods)
	return strings.Join(methods, ", ")
}

func decode(c *gin.Context, target any) bool {
	mediaType, _, mediaErr := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		c.AbortWithStatusJSON(415, gin.H{"error": "unsupported_media_type"})
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	d := json.NewDecoder(c.Request.Body)
	d.DisallowUnknownFields()
	err := d.Decode(target)
	if err == nil {
		var extra any
		if trailing := d.Decode(&extra); trailing != io.EOF {
			if trailing == nil {
				err = fault.Invalid
			} else {
				err = trailing
			}
		}
	}
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			c.AbortWithStatusJSON(413, gin.H{"error": "request_too_large"})
		} else {
			c.AbortWithStatusJSON(400, gin.H{"error": "invalid_json"})
		}
		return false
	}
	return true
}

func errorResponse(err error) (int, string) {
	status, code := 500, "internal_server_error"
	switch {
	case errors.Is(err, fault.Invalid):
		status, code = 422, "invalid_input"
	case errors.Is(err, fault.Unauthenticated):
		status, code = 401, "unauthenticated"
	case errors.Is(err, fault.NotFound):
		status, code = 404, "not_found"
	case errors.Is(err, fault.Conflict):
		status, code = 409, "conflict"
	case errors.Is(err, fault.Forbidden):
		status, code = 403, "forbidden"
	case errors.Is(err, fault.Unavailable):
		status, code = 503, "dependency_unavailable"
	case errors.Is(err, fault.QuotaExceeded):
		status, code = 429, "quota_exceeded"
	case errors.Is(err, fault.Disabled):
		status, code = 503, "ai_disabled"
	case errors.Is(err, fault.PoWRequired):
		status, code = 403, "pow_required"
	case errors.Is(err, fault.PoWInvalid):
		status, code = 400, "pow_invalid"
	case errors.Is(err, fault.RateLimited):
		status, code = 429, "rate_limited"
	}
	return status, code
}

func respondError(c *gin.Context, deps Dependencies, err error) {
	status, code := errorResponse(err)
	if status >= 500 {
		deps.Logger.ErrorContext(c.Request.Context(), "request failed", "error", err)
	}
	if status == 401 {
		c.Header("WWW-Authenticate", "Bearer")
	}
	c.AbortWithStatusJSON(status, generated.ErrorResponse{Error: generated.ErrorResponseError(code)})
}

func respondDiscussionError(c *gin.Context, deps Dependencies, state planning.State, err error) {
	status, code := errorResponse(err)
	if status >= 500 {
		deps.Logger.ErrorContext(c.Request.Context(), "discussion failed after saving input", "error", err)
	}
	c.AbortWithStatusJSON(status, generated.PlanningError{
		Error: generated.ErrorResponseError(code), InputSaved: state.Revision > 0, Revision: state.Revision,
	})
}

type authWindow struct {
	start time.Time
	count int
}
type authLimiter struct {
	mu      sync.Mutex
	windows map[string]authWindow
	active  chan struct{}
	store   RateWindows
}

func (l *authLimiter) middleware(c *gin.Context) {
	now := time.Now()
	key := c.ClientIP()
	if l.store != nil {
		if err := l.store.Take(c.Request.Context(), "auth", key, now, 10); err != nil {
			c.Header("Retry-After", "60")
			c.AbortWithStatusJSON(429, generated.RateLimited{Error: generated.ErrorResponseErrorRateLimited})
			return
		}
	} else {
		l.mu.Lock()
		for key, window := range l.windows {
			if now.Sub(window.start) >= time.Minute {
				delete(l.windows, key)
			}
		}
		w := l.windows[key]
		if w.start.IsZero() {
			w.start = now
		}
		allowed := w.count < 10 && (len(l.windows) < 10000 || w.count != 0)
		if allowed {
			w.count++
			l.windows[key] = w
		}
		l.mu.Unlock()
		if !allowed {
			c.Header("Retry-After", "60")
			c.AbortWithStatusJSON(429, generated.RateLimited{Error: generated.ErrorResponseErrorRateLimited})
			return
		}
	}
	select {
	case l.active <- struct{}{}:
		defer func() { <-l.active }()
		c.Next()
	default:
		c.Header("Retry-After", "1")
		c.AbortWithStatusJSON(429, generated.RateLimited{Error: generated.ErrorResponseErrorRateLimited})
	}
}

func registerBusiness(router *gin.Engine, deps Dependencies) {
	registerCollaborationPreview(router, deps)

	if deps.Users == nil {
		return
	}
	limiter := &authLimiter{windows: make(map[string]authWindow), active: make(chan struct{}, 8), store: deps.RateWindows}
	router.POST("/users", limiter.middleware, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var input generated.RegisterRequest
		if !decode(c, &input) {
			return
		}
		if strings.TrimSpace(input.RegistrationCode) == "" {
			respondError(c, deps, fault.Invalid)
			return
		}
		if !verifyRegistrationProof(c, deps, input) {
			return
		}
		u, err := deps.Users.RegisterWithCode(c.Request.Context(), input.Email, input.Password, input.RegistrationCode)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(201, contractUser(u))
	})
	router.POST("/sessions", limiter.middleware, func(c *gin.Context) {
		var input generated.LoginRequest
		if !decode(c, &input) {
			return
		}
		s, err := deps.Users.Login(c.Request.Context(), input.Email, input.Password)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(201, contractSession(s))
	})
	private := router.Group("", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		parts := strings.Fields(c.GetHeader("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			respondError(c, deps, fault.Unauthenticated)
			return
		}
		token := parts[1]
		u, err := deps.Users.Authenticate(c.Request.Context(), token)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Set("user", u)
		c.Set("token", token)
	})
	private.GET("/users/me", func(c *gin.Context) {
		c.JSON(200, contractUser(c.MustGet("user").(user.User)))
	})
	private.DELETE("/sessions/current", func(c *gin.Context) {
		if err := deps.Users.Logout(c.Request.Context(), c.MustGet("token").(string)); err != nil {
			respondError(c, deps, err)
			return
		}
		c.Status(204)
	})
	registerAdmin(router, private, deps)
	registerRegistrationCodes(private, deps)
	registerUsage(private, deps)
	registerPoW(router, private, deps)
	if deps.Trips == nil {
		return
	}
	private.POST("/trips", func(c *gin.Context) {
		var input generated.CreateTripRequest
		if !decode(c, &input) {
			return
		}
		result, err := deps.Trips.Create(c.Request.Context(), owner(c), input.Idea)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(201, contractTrip(result))
	})
	private.GET("/trips", func(c *gin.Context) {
		limit, err := strconv.ParseInt(c.DefaultQuery("limit", "20"), 10, 32)
		offset, other := strconv.ParseInt(c.DefaultQuery("offset", "0"), 10, 32)
		if err != nil || other != nil {
			respondError(c, deps, fault.Invalid)
			return
		}
		result, err := deps.Trips.List(c.Request.Context(), owner(c), int32(limit), int32(offset))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractTripList(result))
	})
	private.GET("/trips/:id", func(c *gin.Context) {
		result, err := deps.Trips.Get(c.Request.Context(), owner(c), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractTrip(result))
	})
	private.PUT("/trips/:id/pin", func(c *gin.Context) {
		if err := deps.Trips.Pin(c.Request.Context(), owner(c), c.Param("id")); err != nil {
			respondError(c, deps, err)
			return
		}
		c.Status(204)
	})
	private.DELETE("/trips/:id/pin", func(c *gin.Context) {
		if err := deps.Trips.Unpin(c.Request.Context(), owner(c), c.Param("id")); err != nil {
			respondError(c, deps, err)
			return
		}
		c.Status(204)
	})
	private.DELETE("/trips/:id", func(c *gin.Context) {
		removed, err := deps.Trips.Remove(c.Request.Context(), owner(c), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, gin.H{"removed": string(removed)})
	})
	private.GET("/trips/:id/cover", func(c *gin.Context) {
		cover, err := deps.Trips.Cover(c.Request.Context(), owner(c), c.Param("id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractCover(cover))
	})
	private.PUT("/trips/:id/cover", func(c *gin.Context) {
		var input generated.SaveTripCoverRequest
		if !decode(c, &input) {
			return
		}
		sourceURL, author := "", ""
		if input.SourceUrl != nil {
			sourceURL = *input.SourceUrl
		}
		if input.Author != nil {
			author = *input.Author
		}
		cover, err := deps.Trips.SaveCover(c.Request.Context(), owner(c), c.Param("id"), trip.CoverInput{
			ImageData: input.ImageData, ContentType: string(input.ContentType),
			SourceType: trip.CoverSource(input.SourceType), SourceName: input.SourceName,
			SourceURL: sourceURL, Author: author,
		})
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractCover(cover))
	})
	private.DELETE("/trips/:id/cover", func(c *gin.Context) {
		if err := deps.Trips.DeleteCover(c.Request.Context(), owner(c), c.Param("id")); err != nil {
			respondError(c, deps, err)
			return
		}
		c.Status(204)
	})
	router.GET("/covers/:public_id", func(c *gin.Context) {
		cover, err := deps.Trips.CoverContent(c.Request.Context(), c.Param("public_id"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("Cache-Control", "public, max-age=300")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(200, cover.ContentType, cover.Image)
	})
	private.PUT("/trips/:id/idea", func(c *gin.Context) {
		var input generated.UpdateTripIdeaRequest
		if !decode(c, &input) {
			return
		}
		result, err := deps.Trips.UpdateIdea(c.Request.Context(), owner(c), c.Param("id"), input.Revision, input.Idea)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractTrip(result))
	})
	registerPlanning(private, deps)
	registerGeo(private, deps)
	registerMedia(router, private, deps)
	registerWeather(private, deps)
	registerGlobalPlaces(private, deps)
	registerTripPlaces(private, deps)
	registerTripImages(private, router, deps)
	registerCollaboration(private, deps)
	registerSharedPlans(private, deps)
	registerNegotiation(private, deps)
}
func owner(c *gin.Context) string { return c.MustGet("user").(user.User).ID }
