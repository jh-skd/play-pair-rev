package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api"
)

type readinessFunc func(context.Context) error

func (f readinessFunc) CheckReady(ctx context.Context) error { return f(ctx) }

func TestShutdownReadiness(t *testing.T) {
	called := false
	ready := &readiness{checker: readinessFunc(func(context.Context) error { called = true; return nil })}
	ready.stopping.Store(true)
	if err := ready.CheckReady(context.Background()); err == nil || called {
		t.Fatalf("stopping readiness: error = %v, dependency called = %v", err, called)
	}
}

func TestServeShutdown(t *testing.T) {
	for _, test := range []struct {
		name     string
		graceful bool
	}{
		{"drains in-flight request", true},
		{"closes requests at deadline", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			entered := make(chan struct{})
			release := make(chan struct{})
			checker := readinessFunc(func(ctx context.Context) error {
				close(entered)
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			cfg := config{readyTimeout: 5 * time.Second, shutdownTimeout: 50 * time.Millisecond}
			if test.graceful {
				cfg.shutdownTimeout = time.Second
			}
			served := make(chan error, 1)
			go func() {
				served <- serve(ctx, listener, cfg, api.Dependencies{Ready: checker}, slog.New(slog.NewTextHandler(io.Discard, nil)))
			}()
			client := &http.Client{Timeout: 3 * time.Second}
			defer client.CloseIdleConnections()
			requested := make(chan error, 1)
			go func() {
				response, err := client.Get("http://" + listener.Addr().String() + "/ready")
				if err == nil {
					response.Body.Close()
				}
				requested <- err
			}()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("request did not reach readiness checker")
			}
			cancel()
			if test.graceful {
				close(release)
			}
			select {
			case err := <-served:
				if (err == nil) != test.graceful {
					t.Fatalf("shutdown error = %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("shutdown did not complete")
			}
			select {
			case err := <-requested:
				if test.graceful && err != nil {
					t.Fatalf("in-flight request failed: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("request was not released")
			}
		})
	}
}
