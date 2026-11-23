// Package api owns HTTP routing and isolates Gin from the rest of the application.
package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/media"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/places"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/tripimages"
	"github.com/Jason-skd/play-pair-rev/internal/tripplaces"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/Jason-skd/play-pair-rev/internal/weather"
	"github.com/gin-gonic/gin"
)

// ReadinessChecker is the capability required by the readiness endpoint.
type ReadinessChecker interface {
	CheckReady(context.Context) error
}

type Dependencies struct {
	Ready          ReadinessChecker
	ReadyTimeout   time.Duration
	Logger         *slog.Logger
	Users          Users
	Trips          Trips
	Planning       Planning
	Geo            Geo
	Admins         Admins
	Registration   Registration
	Usage          Usage
	PoW            PoW
	RateWindows    RateWindows
	TrustedProxies []string
	Collaboration  Collaboration
	SharedPlans    SharedPlans
	Negotiation    Negotiation
	Media          Media
	Weather        Weather
	Places         Places
	TripPlaces     TripPlaces
	TripImages     TripImages
	RequestTimeout time.Duration
}

type Collaboration interface {
	Create(context.Context, string, string) (collaboration.CreatedInvitation, error)
	Preview(context.Context, string) (collaboration.Preview, error)
	Accept(context.Context, string, string) (string, error)
	Revoke(context.Context, string, string, string) error
}
type Planning interface {
	Get(context.Context, string, string) (planning.State, error)
	Discuss(context.Context, string, string, int64, string, *pow.Proof) (planning.State, error)
	Confirm(context.Context, string, string, int64, []string) (planning.State, error)
	Publish(context.Context, string, string, int64) (planning.State, error)
}

type Geo interface {
	Search(context.Context, string, string) ([]geo.Place, error)
	Place(context.Context, string) (geo.Place, error)
	Walk(context.Context, geo.Coordinate, geo.Coordinate) (geo.Route, error)
	StaticMap(context.Context, geo.MapRequest) (geo.MapImage, error)
}

type Media interface {
	Search(context.Context, media.Query) ([]media.Candidate, error)
	Content(context.Context, string) ([]byte, string, error)
}

type Weather interface {
	Forecast(context.Context, string, int) (weather.Forecast, error)
	History(context.Context, string, string, string) (weather.Forecast, error)
}

type Places interface {
	Search(context.Context, string, string, string, int) ([]places.Place, error)
}

type TripPlaces interface {
	List(context.Context, string) ([]tripplaces.Place, error)
	Resolve(context.Context, string, string, tripplaces.Input) (tripplaces.Place, error)
}

type TripImages interface {
	List(context.Context, string) ([]tripimages.Image, error)
	Get(context.Context, string, string) (tripimages.Image, error)
	Resolve(context.Context, string, string, tripimages.Input) (tripimages.Image, error)
	Content(context.Context, string) ([]byte, string, string, error)
}

type Users interface {
	Register(context.Context, string, string) (user.User, error)
	RegisterWithCode(context.Context, string, string, string) (user.User, error)
	Login(context.Context, string, string) (user.Session, error)
	Authenticate(context.Context, string) (user.User, error)
	Logout(context.Context, string) error
}

type Admins interface {
	Events(context.Context) ([]admin.Event, error)
}

type RateWindows interface {
	Take(context.Context, string, string, time.Time, int) error
}

type PoW interface {
	Challenge(context.Context, pow.Purpose, string, time.Time) (pow.Challenge, error)
	Verify(context.Context, pow.Proof, pow.Purpose, string, time.Time) error
	Required(context.Context, pow.Purpose, string) (bool, error)
}

type Usage interface {
	Config(context.Context) (usage.Config, error)
	UpdateConfig(context.Context, string, usage.Config) (usage.Config, error)
}

type Registration interface {
	Create(context.Context, string, time.Time) (registration.Created, error)
	List(context.Context) ([]registration.Code, error)
	Revoke(context.Context, string, time.Time) error
}

type Trips interface {
	Create(context.Context, string, string) (trip.Trip, error)
	Get(context.Context, string, string) (trip.Trip, error)
	List(context.Context, string, int32, int32) ([]trip.Summary, error)
	UpdateIdea(context.Context, string, string, int64, string) (trip.Trip, error)
	Pin(context.Context, string, string) error
	Unpin(context.Context, string, string) error
	Remove(context.Context, string, string) (trip.Removal, error)
	Cover(context.Context, string, string) (trip.Cover, error)
	CoverContent(context.Context, string) (trip.Cover, error)
	SaveCover(context.Context, string, string, trip.CoverInput) (trip.Cover, error)
	DeleteCover(context.Context, string, string) error
}

type SharedPlans interface {
	Get(context.Context, string, string) (sharedplan.State, error)
	History(context.Context, string, string, int32, int64) ([]sharedplan.State, error)
	Compare(context.Context, string, string, int64, int64) (sharedplan.Comparison, error)
	Revert(context.Context, string, string, int64, int64) (sharedplan.State, error)
	Save(context.Context, string, string, sharedplan.SaveInput) (sharedplan.State, error)
}

type Negotiation interface {
	Snapshot(context.Context, string, string, int64) (negotiation.Snapshot, bool, error)
	Messages(context.Context, string, string, int32, int64) ([]negotiation.DiscussionMessage, error)
	CreateMessage(context.Context, string, string, string, *negotiation.Reference) (negotiation.DiscussionMessage, error)
	CreateRequirement(
		context.Context, string, string, negotiation.CreateRequirementInput,
	) (negotiation.Requirement, error)
	WithdrawRequirement(context.Context, string, string, string) error
	SetPosition(
		context.Context, string, string, negotiation.SetPositionInput,
	) (negotiation.MemberPosition, error)
	CreateCandidate(
		context.Context, string, string, negotiation.CreateCandidateInput,
	) (negotiation.Candidate, error)
	ResolveCandidate(
		context.Context, string, string, string, negotiation.ResolveCandidateInput,
	) (negotiation.Candidate, error)
	CreateProposal(
		context.Context, string, string, negotiation.CreateProposalInput,
	) (negotiation.PlanProposal, error)
	ConfirmProposal(context.Context, string, string, string) (negotiation.PlanProposal, error)
	ApplyProposal(context.Context, string, string, string, int64) (negotiation.PlanProposal, error)
	WithdrawProposal(context.Context, string, string, string) error
	DiscussAI(
		context.Context, string, string, negotiation.AITask, string, *pow.Proof,
	) (negotiation.AICall, error)
	AssistPlan(
		context.Context, string, string, string, string, *pow.Proof,
	) (negotiation.PlanProposal, error)
}

// New constructs the HTTP handler. The caller owns its dependencies.
func New(deps Dependencies) http.Handler {
	checker, timeout, logger := deps.Ready, deps.ReadyTimeout, deps.Logger
	router := gin.New()
	router.HandleMethodNotAllowed = true
	router.RedirectTrailingSlash = false
	router.RedirectFixedPath = false
	if err := router.SetTrustedProxies(deps.TrustedProxies); err != nil {
		panic(fmt.Sprintf("configure trusted proxies: %v", err))
	}
	router.Use(func(c *gin.Context) {
		timeout := deps.RequestTimeout
		if timeout <= 0 {
			timeout = 2 * time.Minute
		}
		aiPath := strings.HasSuffix(c.Request.URL.Path, "/discussion/ai") ||
			strings.HasSuffix(c.Request.URL.Path, "/assistant/plan")
		// Public geocoders such as Nominatim allow one request per second and
		// are shared process-wide, so a map-sized backfill legitimately needs
		// a longer budget than an ordinary JSON request.
		placeResolve := c.Request.Method == http.MethodPut && strings.Contains(c.Request.URL.Path, "/places/")
		if placeResolve {
			timeout = min(timeout, 65*time.Second)
		} else if !strings.HasSuffix(c.Request.URL.Path, "/messages") && !aiPath {
			timeout = min(timeout, 15*time.Second)
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	router.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, recovered any) {
		logger.ErrorContext(c.Request.Context(), "request panicked", "panic", recovered, "stack", string(debug.Stack()))
		c.AbortWithStatusJSON(http.StatusInternalServerError, generated.ErrorResponse{Error: generated.ErrorResponseErrorInternalServerError})
	}))
	router.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, generated.ErrorResponse{Error: generated.ErrorResponseErrorNotFound})
	})
	router.NoMethod(func(c *gin.Context) {
		c.Header("Allow", allowedMethods(router.Routes(), c.Request.URL.Path))
		c.JSON(http.StatusMethodNotAllowed, generated.ErrorResponse{Error: generated.ErrorResponseErrorMethodNotAllowed})
	})
	router.GET("/health", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, generated.Health{Status: generated.Ok})
	})
	router.GET("/ready", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()
		if err := checker.CheckReady(ctx); err != nil {
			logger.WarnContext(ctx, "readiness check failed", "error", err)
			c.JSON(http.StatusServiceUnavailable, generated.NotReady{Status: generated.NotReadyStatusNotReady})
			return
		}
		c.JSON(http.StatusOK, generated.Ready{Status: generated.ReadyStatusReady})
	})
	registerBusiness(router, deps)
	return router
}
