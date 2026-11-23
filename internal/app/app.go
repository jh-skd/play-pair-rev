// Package app assembles capabilities and owns the process resource lifecycle.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/api"
	"github.com/Jason-skd/play-pair-rev/internal/collaboration"
	"github.com/Jason-skd/play-pair-rev/internal/db"
	"github.com/Jason-skd/play-pair-rev/internal/geo"
	"github.com/Jason-skd/play-pair-rev/internal/media"
	"github.com/Jason-skd/play-pair-rev/internal/negotiation"
	"github.com/Jason-skd/play-pair-rev/internal/placelookup"
	"github.com/Jason-skd/play-pair-rev/internal/places"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/providers"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/trip"
	"github.com/Jason-skd/play-pair-rev/internal/tripimages"
	"github.com/Jason-skd/play-pair-rev/internal/tripplaces"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/Jason-skd/play-pair-rev/internal/weather"
)

// Run loads configuration and serves until cancellation or a server failure.
func Run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	startupCtx, cancel := context.WithTimeout(ctx, cfg.startupTimeout)
	store, err := db.Open(startupCtx, cfg.databaseURL)
	cancel()
	if err != nil {
		return err
	}
	defer store.Close()
	users, err := user.New(store)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: cfg.planningTimeout}
	defer client.CloseIdleConnections()
	admins, err := admin.New(store)
	if err != nil {
		return err
	}
	registrations, err := registration.New(store)
	if err != nil {
		return err
	}
	quotas, err := usage.New(store)
	if err != nil {
		return err
	}
	proofs, err := pow.New(store)
	if err != nil {
		return err
	}
	model, err := providers.NewDeepSeek(cfg.deepseekKey, client, providers.NewDeepSeekSearch(cfg.deepseekKey, client), cfg.planningTimeout)
	if err != nil {
		return err
	}
	placeService := geo.New(providers.NewAmap(cfg.amapKey, client))
	// Wikimedia/Wikidata verifies specific places; stock providers are only a
	// destination-cover fallback and are never treated as place verification.
	var stockProvider media.Provider
	switch {
	case cfg.pixabayKey != "":
		stockProvider = providers.NewPixabay(cfg.pixabayKey, client)
	case cfg.pexelsKey != "":
		stockProvider = providers.NewPexels(cfg.pexelsKey, client)
	}
	mediaService, err := media.New(providers.NewWikimedia(client), stockProvider)
	if err != nil {
		return err
	}
	weatherService, err := weather.New(providers.NewMETNorway(client))
	if err != nil {
		return err
	}
	translator := providers.NewMyMemoryTranslator(client)
	placeSearch, err := places.New(
		providers.NewOpenMeteoGeocoder(client),
		providers.NewAmapPlaces(cfg.amapKey, client),
		providers.NewPhoton(client),
		providers.NewWikipediaPlaces(client),
	)
	if err == nil {
		placeSearch.SetTranslator(translator)
	}
	if err != nil {
		return err
	}
	resolver := placelookup.New(placeSearch, translator)
	resolver.SetFallbacks(providers.NewWikipediaPlaces(client), providers.NewNominatim(client))
	tripPlaceService := tripplaces.New(store, resolver)
	tripImageService := tripimages.New(store, mediaService)
	tripImageService.SetLocalizer(placeSearch)
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.httpAddr)
	if err != nil {
		return fmt.Errorf("listen for HTTP: %w", err)
	}
	planner := planning.New(store, model, cfg.planningTimeout)
	planner.SetQuota(quotas)
	planner.SetPoW(proofs)
	negotiator := negotiation.New(store, model, placeService, cfg.planningTimeout)
	negotiator.SetQuota(quotas)
	negotiator.SetPoW(proofs)

	return serve(ctx, listener, cfg, api.Dependencies{
		Ready:          store,
		Users:          users,
		Admins:         admins,
		Registration:   registrations,
		Usage:          quotas,
		PoW:            proofs,
		RateWindows:    store,
		TrustedProxies: cfg.trustedProxies,
		Trips:          trip.New(store),
		Planning:       planner,
		Geo:            placeService,
		Media:          mediaService,
		Weather:        weatherService,
		Places:         placeSearch,
		TripPlaces:     tripPlaceService,
		TripImages:     tripImageService,
		Collaboration:  collaboration.New(store),
		SharedPlans:    sharedplan.New(store),
		Negotiation:    negotiator,
	}, logger)
}

type readiness struct {
	checker  api.ReadinessChecker
	stopping atomic.Bool
}

func (r *readiness) CheckReady(ctx context.Context) error {
	if r.stopping.Load() {
		return errors.New("server is shutting down")
	}
	return r.checker.CheckReady(ctx)
}

func serve(ctx context.Context, listener net.Listener, cfg config, deps api.Dependencies, logger *slog.Logger) error {
	defer listener.Close()
	ready := &readiness{checker: deps.Ready}
	deps.Ready, deps.ReadyTimeout, deps.Logger = ready, cfg.readyTimeout, logger
	deps.RequestTimeout = cfg.planningTimeout
	server := &http.Server{
		Handler:           api.New(deps),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      max(cfg.planningTimeout, cfg.readyTimeout) + 10*time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	logger.Info("HTTP server started", "address", listener.Addr().String())
	select {
	case err := <-result:
		ready.stopping.Store(true)
		_ = server.Close()
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		ready.stopping.Store(true)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		<-result
		return fmt.Errorf("shut down HTTP: %w", err)
	}
	if err := <-result; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve HTTP: %w", err)
	}
	logger.Info("HTTP server stopped")
	return nil
}

// Migrate is the composition entry for the separate migration process.
func Migrate(ctx context.Context, command string, logger *slog.Logger) error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	timeout, err := durationEnv("MIGRATION_TIMEOUT", time.Minute)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return db.Migrate(ctx, databaseURL, command, logger)
}

// PromoteAdmin is the explicit role-management command for an existing account.
func PromoteAdmin(ctx context.Context, email, actor string, logger *slog.Logger) error {
	return manageAdmin(ctx, email, actor, logger, "administrator role ensured", func(ctx context.Context, service *admin.Service) (user.User, error) {
		return service.Promote(ctx, email, actor)
	})
}

// SeedAdmin creates the first administrator only when the database has no administrator yet.
func SeedAdmin(ctx context.Context, email, password, actor string, logger *slog.Logger) error {
	return manageAdmin(ctx, email, actor, logger, "initial administrator seeded", func(ctx context.Context, service *admin.Service) (user.User, error) {
		return service.Seed(ctx, email, password, actor)
	})
}

func manageAdmin(ctx context.Context, email, actor string, logger *slog.Logger, message string, operation func(context.Context, *admin.Service) (user.User, error)) error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	timeout, err := durationEnv("ADMIN_TIMEOUT", 15*time.Second)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	store, err := db.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	service, err := admin.New(store)
	if err != nil {
		return err
	}
	u, err := operation(ctx, service)
	if err != nil {
		return err
	}
	logger.Info(message, "email", u.Email, "actor", actor)
	return nil
}
