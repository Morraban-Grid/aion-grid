.DEFAULT_GOAL := help
.PHONY: up down test-stack help setup build images test lint lint-go lint-arch lint-proto breaking-proto proto-tools test-proto images dev-deps dev-deps-down dev-deps-reset test-deps env run coverage test-integration python-tools python-env lint-python test-python migrate generate check-generate web-env dev-web lint-web test-web test-web-image

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GO_ARCH_LINT := go run github.com/fe3dback/go-arch-lint@v1.19.3
SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
OAPI := go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 --config api/oapi-codegen.yaml
BUF := go run github.com/bufbuild/buf/cmd/buf@v1.76.0
PROTOC_GEN_GO := google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
PROTOC_GEN_GO_GRPC := google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
GRPCIO_TOOLS := grpcio-tools==1.86.1
PYVENV := bin/pyvenv
UV_VERSION := 0.14.0
UVENV := bin/uvenv
# The project environment of the Python worker (ADR-0132). uv keeps the Python 3.14 that it downloads in its own cache.
UV := UV_PROJECT_ENVIRONMENT=$(CURDIR)/bin/pyworker $(CURDIR)/$(UVENV)/bin/uv
PYWORKER := bin/pyworker
# The package manager of the dashboard, inside the project (spec 042).
PNPM_VERSION := 12.30.1
PNPM := $(CURDIR)/bin/pnpm-$(PNPM_VERSION)/node_modules/.bin/pnpm
COMPOSE := docker compose --env-file .env -f deploy/compose/docker-compose.yml

help: ## List the available commands
	@awk -F':.*## ' '/^[a-z0-9-]+:.*## / { printf "  %-10s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

setup: ## Activate the Git hooks (once per clone)
	chmod +x .githooks/commit-msg .githooks/pre-commit
	git config core.hooksPath .githooks

build: ## Compile every package and create bin/aion
	go build ./...
	go build -o bin/aion ./cmd/aion

images: ## Build the container images aion-grid/aion, python-worker and web (needs Docker)
	@command -v docker >/dev/null || { echo "Docker is needed to build the images"; exit 1; }
	docker build -f deploy/docker/aion.Dockerfile -t aion-grid/aion:dev .
	docker build -f deploy/docker/python-worker.Dockerfile -t aion-grid/python-worker:dev .
	docker build -f deploy/docker/web.Dockerfile -t aion-grid/web:dev .

test: ## Run the Go tests and the repository checks
	go test ./...
	python3 -B -m unittest discover -s tests/docs
	python3 -B -m unittest discover -s tests/repo
	@$(MAKE) --no-print-directory test-proto
	@$(MAKE) --no-print-directory test-python
	@$(MAKE) --no-print-directory test-web
	@$(MAKE) --no-print-directory coverage

lint: lint-go lint-arch lint-proto lint-python lint-web ## Run all linters

lint-go: ## Lint and check the format of the Go code
	$(GOLANGCI_LINT) run ./...

lint-arch: ## Check the architecture rules
	$(GO_ARCH_LINT) check

lint-proto: ## Lint the worker contract
	$(BUF) lint

breaking-proto: ## Fail if the worker contract changes in a way that is not compatible with main
	@if git cat-file -e origin/main:proto/aion/worker/v1/worker.proto 2>/dev/null; then \
		$(BUF) breaking --against '.git#ref=refs/remotes/origin/main'; \
	else echo "main has no worker contract yet: nothing to compare"; fi

proto-tools: ## Install the plugins of the contract in bin/tools and grpcio-tools in bin/pyvenv
	@mkdir -p bin/tools
	GOBIN=$(CURDIR)/bin/tools go install $(PROTOC_GEN_GO)
	GOBIN=$(CURDIR)/bin/tools go install $(PROTOC_GEN_GO_GRPC)
	@if [ ! -f "$(PYVENV)/.$(GRPCIO_TOOLS)" ]; then \
		command -v python3 >/dev/null || { echo "python3 with venv is needed to generate the Python code"; exit 1; }; \
		rm -rf $(PYVENV) && python3 -m venv $(PYVENV) && $(PYVENV)/bin/pip install --quiet $(GRPCIO_TOOLS) && touch "$(PYVENV)/.$(GRPCIO_TOOLS)"; \
	fi

test-proto: proto-tools ## Run the Python tests of the worker contract
	$(PYVENV)/bin/python -B -m unittest discover -s tests/proto

env:
	@sh deploy/compose/generate-env.sh .env

up: env images ## Start the whole system on http://localhost:5173 (needs Docker)
	@$(COMPOSE) --profile app up -d --wait --wait-timeout 300 || \
		{ echo "make up failed; see: $(COMPOSE) --profile app logs"; exit 1; }
	@set -a && . ./.env && set +a && printf '%s\n' "$$AION_ADMIN_PASSWORD" | \
		$(COMPOSE) --profile admin run --rm -T admin
	@set -a && . ./.env && set +a && printf '\nAion-Grid is up: http://localhost:5173\nEmail:    admin@aion.localhost\nPassword: %s (AION_ADMIN_PASSWORD in .env)\nMetrics:  http://localhost:%s\n' "$$AION_ADMIN_PASSWORD" "$${AION_GRAFANA_PORT:-3000}"

down: env ## Stop the whole system, keeping data
	$(COMPOSE) --profile app --profile admin down

test-stack: ## Check the running system (after make up)
	python3 -B -m unittest discover -v -s tests/stack

dev-deps: env ## Start the local dependencies and wait until healthy
	$(COMPOSE) up -d --wait --wait-timeout 300
	@set -a && . ./.env && set +a && go run ./cmd/aion admin dashboard-client

dev-deps-down: env ## Stop the local dependencies, keeping data
	$(COMPOSE) --profile app --profile admin down

dev-deps-reset: env ## Stop the local dependencies and DELETE their data
	$(COMPOSE) --profile app --profile admin down --volumes

test-deps: dev-deps ## Check the running dependencies
	python3 -B -m unittest discover -v -s tests/deps

run: build ## Run one role locally: make run ROLE=api
	@sh deploy/compose/run.sh $(ROLE)

coverage: ## Require 80% coverage of the domain and app packages
	@mkdir -p bin
	go test -coverprofile=bin/coverage.out $$(go list ./internal/... | grep -E '/internal/[^/]+/(domain|app)(/|$$)')
	@go tool cover -func=bin/coverage.out | awk '/^total:/ { sub("%", "", $$3); print "coverage of domain and app: " $$3 "%"; if ($$3 + 0 < 80) { print "below the required 80%"; exit 1 } }'

python-tools: ## Install uv in bin/uvenv (needs python3 with venv and internet the first time)
	@if [ ! -f "$(UVENV)/.uv-$(UV_VERSION)" ]; then \
		command -v python3 >/dev/null || { echo "python3 with venv is needed to install uv"; exit 1; }; \
		rm -rf $(UVENV) && python3 -m venv $(UVENV) && $(UVENV)/bin/pip install --quiet uv==$(UV_VERSION) && touch "$(UVENV)/.uv-$(UV_VERSION)"; \
	fi

python-env: python-tools ## Create bin/pyworker with Python 3.14 and the locked dependencies of the Python worker
	cd workers/python && $(UV) sync --frozen --python 3.14

lint-python: python-env ## Lint, check the format and the types of the Python worker
	cd workers/python && $(UV) lock --check
	cd workers/python && $(UV) run --frozen ruff check .
	cd workers/python && $(UV) run --frozen ruff format --check .
	cd workers/python && $(UV) run --frozen mypy

test-python: python-env ## Run the tests of the Python worker with a coverage gate of 80%
	cd workers/python && $(UV) run --frozen pytest

web-env: ## Install pnpm in bin and the dependencies of the dashboard (needs node, and internet the first time)
	@command -v npm >/dev/null || { echo "Node.js 22 or newer is needed for the dashboard"; exit 1; }
	@[ -x $(PNPM) ] || npm install --silent --prefix bin/pnpm-$(PNPM_VERSION) pnpm@$(PNPM_VERSION)
	cd web && CI=true $(PNPM) install --frozen-lockfile

dev-web: web-env ## Serve the dashboard on http://localhost:5173, forwarding to the local API and Hydra
	cd web && $(PNPM) run dev

lint-web: web-env ## Lint, check the format and the types of the dashboard
	cd web && $(PNPM) run lint

test-web: web-env ## Run the tests of the dashboard
	cd web && $(PNPM) run test

test-web-image: ## Build the image of the dashboard and test it (needs Docker)
	python3 -B -m unittest discover -s tests/web

test-integration: python-env ## Run the integration tests (needs Docker)
	go test -tags=integration -timeout 20m ./...

migrate: build ## Apply the migrations to the local database
	@sh deploy/compose/run.sh migrate up

generate: proto-tools web-env ## Generate the code from db/, api/ and proto/
	$(SQLC) generate
	$(OAPI) -o internal/shared/api/openapi.gen.go api/openapi.yaml
	rm -rf internal/execution/adapters/grpc/gen
	$(BUF) generate
	sh proto/generate-python.sh
	cd web && $(PNPM) run generate

check-generate: proto-tools web-env ## Fail if the generated code is out of date
	$(SQLC) diff
	@mkdir -p bin
	$(OAPI) -o bin/openapi.gen.tmp api/openapi.yaml
	diff -u internal/shared/api/openapi.gen.go bin/openapi.gen.tmp
	@tmp=$$(mktemp -d) && \
		$(BUF) generate -o "$$tmp" && \
		sh proto/generate-python.sh "$$tmp/python" && \
		diff -r "$$tmp/internal/execution/adapters/grpc/gen" internal/execution/adapters/grpc/gen && \
		diff -r -x __pycache__ "$$tmp/python" workers/python/aion_worker/gen
	cd web && $(PNPM) exec openapi-typescript ../api/openapi.yaml -o $(CURDIR)/bin/schema.tmp.d.ts
	diff -u web/src/lib/api/schema.d.ts bin/schema.tmp.d.ts
