# Aion-Grid

Aion-Grid is a distributed asynchronous task orchestration and processing engine, built as a
portfolio and learning project.

> **Work in progress.** The repository contains the design documentation, the local
> dependencies and the shared building blocks of the code. No feature is usable yet.

## Requirements

- Go 1.27.4
- GNU Make
- Python 3 (repository checks)
- Docker with Compose v2.20 or newer, and curl (local dependencies)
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
| `make dev-deps` | Start the local dependencies |
| `make dev-deps-down` | Stop them, keeping data |
| `make dev-deps-reset` | Stop them and delete their data |
| `make test-deps` | Check the running dependencies |
| `make run ROLE=api` | Run one role locally |
| `make migrate` | Apply the migrations to the local database |
| `make generate` | Generate the code from `db/` and `api/` |
| `make test-integration` | Run the integration tests (needs Docker) |
| `make coverage` | Check the coverage of `domain/` and `app/` |
| `make build` | Compile every package and create `bin/aion` |
| `make test` | Run the Go tests and the repository checks |
| `make lint` | Run all linters (`make lint-go`, `make lint-arch`) |

## Local dependencies

`make dev-deps` starts them and generates local secrets into `.env` on the first run.

| Service | Address |
|---|---|
| PostgreSQL | `127.0.0.1:5432` (change with `AION_DEV_POSTGRES_PORT` in `.env`) |
| Redis | `127.0.0.1:6379` |
| Ory Hydra (public / admin) | <http://127.0.0.1:4444> / <http://127.0.0.1:4445> |
| SeaweedFS S3 | <http://127.0.0.1:8333> |
| Mailpit (web / SMTP) | <http://127.0.0.1:8025> / `127.0.0.1:1025` |

`make dev-deps-down` stops them and keeps the data. `make dev-deps-reset` deletes the data.

## Running a role

With the local dependencies running, `make run ROLE=api` starts a role. The roles are `api`
(port 8080), `scheduler` (8081), `worker` (8082) and `gateway` (8083). Each one answers
`/healthz` and `/readyz`; `api` also serves the REST API. Stop it with Ctrl+C.

## API

The contract of the REST API is `api/openapi.yaml`; the endpoints are added to it as they are
built. Errors are RFC 9457 Problem Details and every response of `aion api` carries
`X-Request-ID`.

`GET /api/v1/task-types` lists the task types and the JSON Schema of their payloads. It needs no
token until authentication is added (ADR-0086).

`GET /api/v1/tasks/{id}`, `GET /api/v1/tasks` (filters `status`, `type`, `priority`, `created_from`,
`created_to`; pages with `limit` and `cursor`) and `GET /api/v1/tasks/{id}/executions` read tasks. They
need no token yet either (ADR-0093).

`POST /api/v1/tasks` submits a task (run `make migrate` first). It needs no token yet and every
task belongs to the client `anonymous` (ADR-0089). Nothing runs tasks yet, so they stay `pending`.

```sh
curl -i http://127.0.0.1:8080/api/v1/tasks \
  -H 'Content-Type: application/json' -H 'Idempotency-Key: example-1' \
  -d '{"type":"chaos.run","payload":{"sleep_ms":100}}'
```

## Database

With the local dependencies running, `make migrate` creates or updates the tables. `bin/aion
migrate status` and `bin/aion migrate down` need `AION_DATABASE_URL`. `down` deletes the data
held by what it reverts.

## Documentation

- [Specification](docs/SPEC.md)
- [Architecture](docs/ARCHITECTURE.md)
- [Roadmap](docs/ROADMAP.md)
- [Architecture decision records](docs/adr/)

## License

[MIT](LICENSE)
