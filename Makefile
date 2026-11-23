# Makefile: local Docker workflow. Run `make help` for the list of targets.
# Only Docker and make are required; the Go toolchain and linters run in containers.

SHELL := /bin/bash
.DEFAULT_GOAL := help

COMPOSE := docker compose
GO_IMAGE := golang:1.27
LINT_IMAGE := golangci/golangci-lint:v2.15.0
# Named volumes keep module and build caches between runs.
DOCKER_GO := docker run --rm -v "$(CURDIR)":/src -w /src -e GOFLAGS=-buildvcs=false \
	-v go-architecture-gomod:/go/pkg/mod -v go-architecture-gocache:/root/.cache
# Integration tests start PostgreSQL with testcontainers through the host's Docker.
DOCKER_TC := $(DOCKER_GO) -v /var/run/docker.sock:/var/run/docker.sock --network host \
	-e TESTCONTAINERS_HOST_OVERRIDE=localhost

.PHONY: help up down clean logs ps smoke test test-unit lint

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

up: ## Build and start PostgreSQL and all services (ports 8081-8084)
	$(COMPOSE) up -d --build --wait

down: ## Stop everything (the database volume is kept)
	$(COMPOSE) down

clean: ## Stop everything and delete the database volume
	$(COMPOSE) down -v

logs: ## Follow the logs of all services
	$(COMPOSE) logs -f

ps: ## Show the running containers
	$(COMPOSE) ps

smoke: ## Run the curl scenario against every running service
	scripts/smoke.sh

test: ## Run all tests, including PostgreSQL integration tests, with the race detector
	$(DOCKER_TC) $(GO_IMAGE) go test -race -cover ./...

test-unit: ## Run only the tests that need no Docker (-short)
	$(DOCKER_GO) $(GO_IMAGE) go test -race -short ./...

lint: ## Run go vet and golangci-lint
	$(DOCKER_GO) $(GO_IMAGE) go vet ./...
	$(DOCKER_GO) $(LINT_IMAGE) golangci-lint run
