package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Jason-skd/play-pair-rev/internal/app"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(os.Args[1:], logger); err != nil {
		logger.Error("administrator command failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string, logger *slog.Logger) error {
	flags := flag.NewFlagSet("admin", flag.ContinueOnError)
	email := flags.String("email", "", "email of the account to promote")
	actor := flags.String("actor", "", "identity recorded as the operator")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *email == "" || *actor == "" {
		return errors.New("usage: admin --email <email> --actor <operator>")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.PromoteAdmin(ctx, *email, *actor, logger)
}
