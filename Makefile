.DEFAULT_GOAL := help
.PHONY: help setup build images test lint lint-go lint-arch images dev-deps dev-deps-down dev-deps-reset test-deps env run coverage test-integration migrate generate check-generate

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GO_ARCH_LINT := go run github.com/fe3dback/go-arch-lint@v1.19.3
SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
OAPI := go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 --config api/oapi-codegen.yaml
COMPOSE := docker compose --env-file .env -f deploy/compose/docker-compose.yml

help: ## List the available commands
	@awk -F':.*## ' '/^[a-z0-9-]+:.*## / { printf "  %-10s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

setup: ## Activate the Git hooks (once per clone)
	chmod +x .githooks/commit-msg .githooks/pre-commit
	git config core.hooksPath .githooks

build: ## Compile every package and create bin/aion
	go build ./...
	go build -o bin/aion ./cmd/aion

images: ## Build the container image aion-grid/aion:dev (needs Docker)
	@command -v docker >/dev/null || { echo "Docker is needed to build the image"; exit 1; }
	docker build -f deploy/docker/aion.Dockerfile -t aion-grid/aion:dev .

test: ## Run the Go tests and the repository checks
	go test ./...
	python3 -B -m unittest discover -s tests/docs
	python3 -B -m unittest discover -s tests/repo
	@$(MAKE) --no-print-directory coverage

lint: lint-go lint-arch ## Run all linters

lint-go: ## Lint and check the format of the Go code
	$(GOLANGCI_LINT) run ./...

lint-arch: ## Check the architecture rules
	$(GO_ARCH_LINT) check

env:
	@sh deploy/compose/generate-env.sh .env

dev-deps: env ## Start the local dependencies and wait until healthy
	$(COMPOSE) up -d --wait --wait-timeout 300

dev-deps-down: env ## Stop the local dependencies, keeping data
	$(COMPOSE) down

dev-deps-reset: env ## Stop the local dependencies and DELETE their data
	$(COMPOSE) down --volumes

test-deps: dev-deps ## Check the running dependencies
	python3 -B -m unittest discover -v -s tests/deps

run: build ## Run one role locally: make run ROLE=api
	@sh deploy/compose/run.sh $(ROLE)

coverage: ## Require 80% coverage of the domain and app packages
	@mkdir -p bin
	go test -coverprofile=bin/coverage.out $$(go list ./internal/... | grep -E '/internal/[^/]+/(domain|app)(/|$$)')
	@go tool cover -func=bin/coverage.out | awk '/^total:/ { sub("%", "", $$3); print "coverage of domain and app: " $$3 "%"; if ($$3 + 0 < 80) { print "below the required 80%"; exit 1 } }'

test-integration: ## Run the integration tests (needs Docker)
	go test -tags=integration -timeout 20m ./...

migrate: build ## Apply the migrations to the local database
	@sh deploy/compose/run.sh migrate up

generate: ## Generate the code from db/ and api/
	$(SQLC) generate
	$(OAPI) -o internal/shared/api/openapi.gen.go api/openapi.yaml

check-generate: ## Fail if the generated code is out of date
	$(SQLC) diff
	@mkdir -p bin
	$(OAPI) -o bin/openapi.gen.tmp api/openapi.yaml
	diff -u internal/shared/api/openapi.gen.go bin/openapi.gen.tmp
