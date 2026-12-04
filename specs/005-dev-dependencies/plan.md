# 005 — Plan

## Modules and layers touched

None. No application code.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

Only Hydra's own schema, applied by `hydra migrate sql` in a one-shot service.

## API / contract changes (openapi.yaml, proto)

None.

## Files

| File | Content |
|---|---|
| `deploy/compose/docker-compose.yml` | project name `aion`, the services below, named volumes |
| `deploy/compose/init-hydra-db.sql` | creates the `hydra` database on first start |
| `deploy/compose/generate-env.sh` | adds the missing secrets to `.env` (mode 600), never changes existing ones |
| `deploy/hydra/hydra.yml` | issuer `http://localhost:4444`, login and consent URLs, `strategies.access_token: jwt` |
| `Makefile` | `dev-deps`, `dev-deps-down`, `dev-deps-reset`, `test-deps` |
| `.github/workflows/ci.yml` | job `dev-deps`: `make test-deps` |
| `.env.example`, `README.md` | the new variables and commands |

| Service | Published on `127.0.0.1` | Data kept | Health check |
|---|---|---|---|
| `postgres` | 5432, or `AION_DEV_POSTGRES_PORT` (ADR-0076) | volume | `pg_isready` over TCP |
| `redis` (append-only file on) | 6379 | volume | `redis-cli ping` |
| `hydra-migrate` | none | — | runs once and exits |
| `hydra` (`--dev`, telemetry off) | 4444, 4445 | in PostgreSQL | both readiness endpoints |
| `seaweedfs` (`weed mini`, admin UI and WebDAV off) | 8333 | volume | signed request to the bucket |
| `mailpit` | 8025, 1025 | not kept | built into the image |

Secrets generated into `.env`: `AION_DEV_POSTGRES_PASSWORD`, `AION_DEV_HYDRA_SYSTEM_SECRET`,
`AION_DEV_S3_ACCESS_KEY`, `AION_DEV_S3_SECRET_KEY`. Redis has no password; it is reachable only
from the local machine. Locally, Hydra and the application share the PostgreSQL superuser.

## Dependencies added (exact versions, license)

| Image | License |
|---|---|
| `postgres:18.7-alpine` | PostgreSQL License |
| `redis:8.12.0-alpine` | AGPL-3.0 (one of its three license options) |
| `oryd/hydra:v26.2.0` | Apache-2.0 |
| `chrislusf/seaweedfs:4.56` | Apache-2.0 |
| `axllent/mailpit:v1.34.1` | MIT |

Redis 8.12.1 is released but its official image is not published yet. Versions are updated by hand
(ADR-0073). Build tools: Docker with Compose v2.20 or newer, and `curl` for the S3 checks.

## Observability (metrics, logs, spans)

Container logs only (`docker compose logs`). The observability stack is Phase 6.

## Test plan (unit / integration / contract / E2E per AC)

- `tests/repo/test_compose.py`, in `make test`: static checks, no Docker needed.
- `tests/deps/test_deps.py`, in `make test-deps`: checks against the running services.

| AC | Test | What it asserts |
|---|---|---|
| AC-005-01 | `test_ac_005_01_up_is_healthy` | `make dev-deps` twice; the five services report healthy |
| AC-005-02 | `test_ac_005_02_postgres` | server version 18; both databases |
| AC-005-03 | `test_ac_005_03_redis` | version 8; `PONG` |
| AC-005-04 | `test_ac_005_04_hydra_jwt` | creates a temporary client, gets a JWT, deletes the client |
| AC-005-05 | `test_ac_005_05_s3` | writes, reads and deletes an object |
| AC-005-06 | `test_ac_005_06_mail` | sends a message, finds it, deletes it |
| AC-005-07 | `test_ac_005_07_data_persists` | writes a temporary table, stops, starts, reads it, drops it |
| AC-005-08 | `test_ac_005_08_pinned_and_local` | exact image tags; every port starts with `127.0.0.1:` |
| AC-005-09 | `test_ac_005_09_no_secrets` | secrets only as variables; the generator creates them, mode 600, and keeps existing values |

`make test-deps` restarts the services (AC-005-07). It keeps all data.

## Commits and GitHub steps

On branch `chore/005-dev-dependencies`:

1. `docs: add spec, plan, tasks and ADRs for 005`
2. `test(repo): add dependency verification`
3. `build: add local dependencies with docker compose`

After the pull request shows `dev-deps` green, it is added to the required checks of `main`. This
is confirmed with the owner, who merges with squash.

## Risks and rollback

- Another project using the same ports (the owner has a stopped project with its own PostgreSQL):
  start only one at a time.
- SeaweedFS is a large image (about 1 GB), which slows the CI job.
- Rollback: `make dev-deps-reset` and delete the branch.
