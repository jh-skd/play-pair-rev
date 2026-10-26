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
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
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
	Walk(context.Context, geo.Coordinate, geo.Coordinate) (geo.Route, error)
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
	List(context.Context, string, int32, int32) ([]trip.Trip, error)
	UpdateIdea(context.Context, string, string, int64, string) (trip.Trip, error)
}

type SharedPlans interface {
	Get(context.Context, string, string) (sharedplan.State, error)
	History(context.Context, string, string, int32, int64) ([]sharedplan.State, error)
	Save(context.Context, string, string, sharedplan.SaveInput) (sharedplan.State, error)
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
		if !strings.HasSuffix(c.Request.URL.Path, "/messages") {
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
