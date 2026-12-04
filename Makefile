.DEFAULT_GOAL := help
.PHONY: help build test

help: ## List the available commands
	@awk -F':.*## ' '/^[a-z0-9-]+:.*## / { printf "  %-10s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: ## Compile every package and create bin/aion
	go build ./...
	go build -o bin/aion ./cmd/aion

test: ## Run the Go tests and the repository checks
	go test ./...
	python3 -B -m unittest discover -s tests/docs
	python3 -B -m unittest discover -s tests/repo
