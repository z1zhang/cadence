# Cadence — development commands (Windows Git Bash compatible)
SHELL := /bin/sh

GO      ?= go
MODULE  := cadence
WEB_DIR := web

.PHONY: help tidy fmt lint vet test build generate run-db

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-18s %s\n", $$1, $$2}'

tidy: ## Run go mod tidy
	$(GO) mod tidy

fmt: ## Format Go code
	$(GO) fmt ./...

lint: ## Run golangci-lint
	golangci-lint run ./...

vet: ## Run go vet
	$(GO) vet ./...

test: ## Run unit tests (integration tests need Docker; run with TAG=integration)
	$(GO) test ./...

test-integration: ## Run integration tests (requires a migrated database)
	# -p 1: the packages share one database and the reminder package runs a
	# global worker tick that expires other packages' fixtures; running
	# packages in parallel makes that race real.
	$(GO) test -tags=integration -p 1 -count=1 ./...

build: ## Build all binaries into bin/
	$(GO) build -o bin/ ./cmd/...

generate: ## Regenerate OpenAPI types
	cd $(WEB_DIR) && npm run generate

run-db: ## DEV ONLY: start throwaway postgres for local dev
	docker run --rm -d --name subtrack-pg -e POSTGRES_PASSWORD=dev -e POSTGRES_USER=dev -e POSTGRES_DB=subtrack -p 5432:5432 postgres:17
