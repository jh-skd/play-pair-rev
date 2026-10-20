.PHONY: run build fmt fmt-check vet test test-integration test-live generate generate-check check check-local up db-up down migrate

run:
	GIN_MODE=release go run ./cmd/server

build:
	go build -o bin/server ./cmd/server
	go build -o bin/migrate ./cmd/migrate

fmt:
	gofmt -w cmd internal

fmt-check:
	@test -z "$$(gofmt -l cmd internal)" || { gofmt -l cmd internal; exit 1; }

vet:
	go vet ./...

test:
	go test -race -timeout 60s ./...

test-integration:
	@test -n "$$TEST_DATABASE_URL" || { echo 'TEST_DATABASE_URL is required'; exit 1; }
	go test -race -timeout 90s -tags=integration ./...

test-live:
	go test -timeout 180s -tags=live -run '^TestLiveProviders$$' ./internal/providers

generate:
	go tool sqlc generate

generate-check:
	go tool sqlc diff

check: fmt-check vet build test generate-check test-integration

check-local:
	@test -f .env || { echo '.env is required; copy .env.example to .env'; exit 1; }
	@set -a; . ./.env; set +a; $(MAKE) check

up:
	docker compose up --build -d --wait --wait-timeout 180 app

db-up:
	docker compose up -d --wait --wait-timeout 90 db

down:
	docker compose down

migrate:
	go run ./cmd/migrate $(or $(ACTION),up)
