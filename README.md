# Aion-Grid

Aion-Grid is a distributed asynchronous task orchestration and processing engine, built as a
portfolio and learning project.

> **Work in progress.** The repository currently contains the design documentation and an empty
> code skeleton. No feature is usable yet.

## Requirements

- Go 1.27.4
- GNU Make
- Python 3 (repository checks)
- gitleaks 8.30.1: `go install github.com/zricethezav/gitleaks/v8@v8.30.1`

The linters are downloaded by `make lint` at pinned versions; nothing else needs installing.

## Setup

Run `make setup` once after cloning. It activates the Git hooks, which remove AI attribution from
commit messages and reject commits that contain secrets.

## Commands

| Command | Description |
|---|---|
| `make help` | List the available commands |
| `make setup` | Activate the Git hooks (once per clone) |
| `make build` | Compile every package and create `bin/aion` |
| `make test` | Run the Go tests and the repository checks |
| `make lint` | Run all linters (`make lint-go`, `make lint-arch`) |

## Documentation

- [Specification](docs/SPEC.md)
- [Architecture](docs/ARCHITECTURE.md)
- [Roadmap](docs/ROADMAP.md)
- [Architecture decision records](docs/adr/)

## License

[MIT](LICENSE)
