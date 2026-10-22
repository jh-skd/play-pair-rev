package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/Jason-skd/play-pair-rev/internal/app"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(os.Args[1:], os.Stdin, logger); err != nil {
		logger.Error("administrator seed failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, logger *slog.Logger) error {
	flags := flag.NewFlagSet("seed-admin", flag.ContinueOnError)
	email := flags.String("email", "", "email of the initial administrator")
	actor := flags.String("actor", "", "identity recorded as the operator")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *email == "" || *actor == "" {
		return errors.New("usage: seed-admin --email <email> --actor <operator> (password on stdin)")
	}
	password, err := readPassword(stdin)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.SeedAdmin(ctx, *email, password, *actor, logger)
}

func readPassword(reader io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(reader, 74)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read administrator password: %w", err)
	}
	password := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if password == "" {
		return "", errors.New("administrator password is required")
	}
	if len(password) > 72 {
		return "", errors.New("administrator password must not exceed 72 bytes")
	}
	return password, nil
}
