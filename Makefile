-include .env
export

DATABASE_URL ?= postgres://nsosyal:nsosyal@localhost:5432/nsosyal?sslmode=disable
MIGRATE = docker run --rm --network host -v "$(CURDIR)/migrations:/migrations:ro" migrate/migrate:v4.20.1 -path=/migrations -database "$(DATABASE_URL)"

.PHONY: run build test test-race cover lint up down logs migrate-up migrate-down migrate-new

run: ## Run the API locally (needs `make up` for Postgres)
	go run ./cmd/api

build:
	CGO_ENABLED=0 go build -o bin/api ./cmd/api

test:
	go test ./...

test-race:
	go test -race ./...

cover:
	go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out

lint:
	go vet ./...
	golangci-lint run

up: ## Build and start the whole stack
	docker compose up -d --build

down:
	docker compose down

logs:
	docker compose logs -f api

migrate-up:
	$(MIGRATE) up

migrate-down: ## Roll back the last migration
	$(MIGRATE) down 1

migrate-new: ## make migrate-new name=add_x
	docker run --rm -v "$(CURDIR)/migrations:/migrations" migrate/migrate:v4.20.1 create -ext sql -dir /migrations -seq $(name)
