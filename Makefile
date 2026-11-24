OAPI_CODEGEN := $(CURDIR)/.tools/bin/oapi-codegen
OAPI_VERSION := v2.8.0

.PHONY: run dev local build fmt fmt-check vet test test-integration test-live test-scripts tools openapi-generate openapi-verify generate generate-check check check-local up db-up down migrate

dev:
	./scripts/dev-local.sh

local:
	@test -f .env || { echo '.env is required; copy .env.example to .env'; exit 1; }
	@docker info >/dev/null 2>&1 || { echo 'Docker Desktop is not running; start it and wait for Engine running, then retry'; exit 1; }
	@set -a; . ./.env; set +a; \
		DATABASE_URL="$${DATABASE_URL:-$${TEST_DATABASE_URL:-}}"; \
		test -n "$$DATABASE_URL" || { echo 'DATABASE_URL or TEST_DATABASE_URL is required in .env'; exit 1; }; \
		export DATABASE_URL; \
		$(MAKE) --no-print-directory db-up migrate dev

run:
	GIN_MODE=release go run ./cmd/server

build:
	go build -o bin/server ./cmd/server
	go build -o bin/migrate ./cmd/migrate
	go build -o bin/admin ./cmd/admin
	go build -o bin/seed-admin ./cmd/seed-admin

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
	go test -timeout 180s -tags=live -run '^TestLive' ./internal/providers

test-scripts:
	./scripts/test-production-deploy.sh

generate:
	$(MAKE) openapi-generate
	go tool sqlc generate

$(OAPI_CODEGEN):
	GOBIN=$(CURDIR)/.tools/bin go install github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@$(OAPI_VERSION)

tools: $(OAPI_CODEGEN)

openapi-generate: $(OAPI_CODEGEN)
	$(OAPI_CODEGEN) --config api/codegen.yaml api/openapi.yaml

generate-check:
	$(MAKE) openapi-verify
	go tool sqlc diff

openapi-verify: $(OAPI_CODEGEN)
	./scripts/check-openapi.sh

check: fmt-check vet build test test-scripts generate-check test-integration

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
