# 007 — Plan

## Modules and layers touched

`platform` (all layers), `shared/{config,database,httpserver}` and `cmd/aion`.

## Domain changes (entities, states, errors)

`platform/domain`: a readiness `Report` (overall status and one status per check).

## Ports (new/changed interfaces)

`platform/ports`: `HealthChecker` (`Name`, `Check(ctx)`).

`platform/app`: the readiness use case. It runs the checks at the same time, gives each one 3
seconds, and reports not ready once the process is stopping.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `platform/adapters/http`: Gin routes `GET /healthz` and `GET /readyz`.
- `platform/adapters/postgres`: ping through a pgx pool.
- `platform/adapters/redis`: `PING`.

## Composition and shared code

- `cmd/aion`: reads the subcommand (standard library, no CLI framework), loads the configuration,
  builds the connections and the module, and runs until a signal.
- `shared/database`: creates the PostgreSQL pool and the Redis client. Connections are opened
  lazily, so a dependency that is down does not stop the start.
- `shared/httpserver`: listens, serves and shuts down within `AION_SHUTDOWN_GRACE`.
- `shared/config`: adds `AION_HTTP_ADDR`, `AION_DATABASE_URL` and `AION_REDIS_URL`. Parse errors
  never repeat the value.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None: health endpoints are outside `/api/v1` and the contract starts in spec 009.

## Build and CI

| Item | Content |
|---|---|
| `make run ROLE=…` | builds, reads `.env`, sets the two connection URLs and runs the role |
| `make test-integration` | `go test -tags=integration ./...` (needs Docker) |
| `make coverage` | coverage of `internal/*/domain` and `internal/*/app`, fails below 80%; part of `make test` |
| CI | new job `test-integration`, added to the required checks of `main` after it has run |
| `.env.example`, `README.md` | new settings and commands |

## Change to an earlier spec

AC-002-03 says the binary run without arguments exits with code 0. AC-007-01 requires the
opposite. AC-002-03 is marked as superseded by AC-007-01 and its test is removed.

## Dependencies added (exact versions, license)

| Module | Version | License | Use |
|---|---|---|---|
| `github.com/gin-gonic/gin` | v1.12.0 | MIT | HTTP |
| `github.com/jackc/pgx/v5` | v5.13.0 | MIT | PostgreSQL |
| `github.com/redis/go-redis/v9` | v9.24.1 | BSD-2-Clause | Redis |
| `github.com/testcontainers/testcontainers-go` and its `postgres` and `redis` modules | v0.45.0 | MIT | integration tests |

Test containers use the same images as the compose file.

## Observability (metrics, logs, spans)

JSON logs for start, listening address, stop and failed readiness checks (with the cause, which
never appears in the response). No metrics or spans yet.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Test | Level |
|---|---|---|
| AC-007-01 | `TestAC_007_01_Usage` | unit |
| AC-007-02 | `TestAC_007_02_RoleStarts` | unit |
| AC-007-03 | `TestAC_007_03_Liveness` | unit, fake checkers |
| AC-007-04 | `TestAC_007_04_ReadyWithRealDependencies` | integration |
| AC-007-05 | `TestAC_007_05_NotReady` (fakes) and `TestAC_007_05_UnreachableDependencies` | unit and integration |
| AC-007-06 | `TestAC_007_06_SignalsStopTheProcess` | builds and runs the binary |
| AC-007-07 | `TestAC_007_07_StartFailures` | unit |
| AC-007-08 | `test_ac_007_08_coverage_gate` in `tests/repo`: an uncovered function in a temporary copy makes `make coverage` fail | repository check |

## Commits

On branch `feat/007-cli-health`:

1. `docs: add spec, plan, tasks and ADR-0079 for 007`
2. `test(platform): add cli and health tests`
3. `feat(platform): add role subcommands and health endpoints`

## Risks and rollback

- testcontainers brings many indirect modules, used only by tests.
- The first integration run downloads a helper image.
- Rollback: revert the squash commit and remove the required check.
