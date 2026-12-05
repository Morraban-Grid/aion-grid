# 008 — Plan

## Modules and layers touched

`db/` (new), `shared/database`, `cmd/aion` and `tasks/adapters/postgres` (generated code only).

## Domain changes (entities, states, errors)

None. The task entity and its states are spec 010.

## Ports (new/changed interfaces)

None.

## Composition and shared code

- `db/migrations`: the SQL files and a small Go file that embeds them. New component in
  `.go-arch-lint.yml`, used by `cmd` only.
- `shared/database`: `Migrate(ctx, url, files, action, logger)` runs goose (as a library) through
  the pgx `database/sql` driver. It connects with a 10 s limit. Errors about the URL or the
  connection are replaced, so they never repeat it.
- `cmd/aion`: `aion migrate up|down|status`. It reads `AION_DATABASE_URL` and `AION_LOG_LEVEL`,
  logs each migration as JSON with `role` = `migrate`, and exits 0, 1 (failure) or 2 (wrong usage).

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `db/queries/tasks.sql`: `GetTask` (one task by id).
- `sqlc.yaml`: engine `postgresql`, schema `db/migrations`, driver `pgx/v5`, `uuid` mapped to the
  standard library `uuid.UUID`, output `internal/tasks/adapters/postgres/sqlcgen`.

## Data changes (migrations)

`db/migrations/00001_initial_schema.sql`, with its up and down parts, run in one transaction.
All columns are `not null` unless marked as optional (`?`).

| Table | Columns | Rules |
|---|---|---|
| `tasks` | `id uuid`, `type text`, `priority text`, `status text`, `payload jsonb`, `process_at timestamptz?`, `timeout_seconds integer`, `max_retries integer`, `attempt_count integer`, `result jsonb?`, `result_refs jsonb?`, `last_error text?`, `idempotency_key text?`, `client_id text`, `trace_id text?`, `created_at`, `updated_at`, `finished_at timestamptz?` | PK `id`; checks on `priority`, `status` (9 states), `timeout_seconds > 0`, counts `>= 0`; indexes `(status, created_at)`, `(type, created_at)` |
| `idempotency_keys` | `client_id text`, `key text`, `body_hash text`, `task_id uuid`, `expires_at timestamptz` | PK `(client_id, key)`; FK task, cascade; index `task_id` |
| `executions` | `id uuid`, `task_id uuid`, `attempt_number integer`, `worker_id uuid`, `started_at`, `finished_at?`, `outcome text?`, `error text?` | PK `id`; FK task, cascade; check on `outcome` (7 values) and `attempt_number > 0`; index `(task_id, attempt_number)` |
| `outbox_events` | `id uuid`, `task_id uuid`, `kind text`, `created_at`, `published_at?` | PK `id`; FK task, cascade; check on `kind`; index `task_id`; partial index on `created_at` where not published |
| `cron_schedules` | `id uuid`, `name text`, `cron_expr text`, `timezone text`, `task_type text`, `payload jsonb`, `priority text`, `paused boolean`, `last_fired_at?`, `next_fire_at?` | PK `id`; unique `name`; check on `priority` |
| `workers` | `id uuid`, `runtime text`, `hostname text`, `queues text[]`, `concurrency integer`, `status text`, `last_heartbeat_at`, `running_count integer`, `started_at` | PK `id`; checks on `runtime`, `status`, `concurrency > 0`, `running_count >= 0`; index `(status, last_heartbeat_at)` |
| `audit_log` | `id uuid`, `entity text`, `entity_id text`, `action text`, `from_state text?`, `to_state text?`, `actor text`, `reason text?`, `at timestamptz` | PK `id`; index `(entity, entity_id, at)` |
| `users` | `id uuid`, `email citext`, `password_hash text`, `role text`, `active boolean`, `created_at`, `updated_at` | PK `id`; unique `email`; check on `role` |
| `oauth_clients` | `client_id text`, `name text`, `scopes text[]`, `created_by uuid`, `created_at`, `revoked_at?` | PK `client_id` |

The migration creates the `citext` extension and the down part removes it.

## API / contract changes (openapi.yaml, proto)

None.

## Build and CI

| Item | Content |
|---|---|
| `make migrate` | builds and runs `aion migrate up` against the local database (needs `make dev-deps`) |
| `make generate` | runs sqlc |
| `make check-generate` | `sqlc diff`: fails if the generated code is out of date |
| CI | `make check-generate` is a new step of the `lint-go` job, already required on `main` |
| `README.md`, `docs/SPEC.md` | new commands; data model updated for ADR-0080 |

## Dependencies added (exact versions, license)

| Module | Version | License | Use |
|---|---|---|---|
| `github.com/pressly/goose/v3` | v3.30.2 | MIT | migrations (library) |
| `github.com/sqlc-dev/sqlc` | v1.31.1 | MIT | code generation, run with `go run`, not added to `go.mod` |

pgx and testcontainers are already dependencies.

## Observability (metrics, logs, spans)

JSON logs: each migration applied or reverted, and the state of each one for `status`.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Test | Level |
|---|---|---|
| AC-008-01 | `TestAC_008_01_Up` (builds the binary, runs it outside the repository) | integration |
| AC-008-02 | `TestAC_008_02_UpTwice` | integration |
| AC-008-03 | `TestAC_008_03_DownStatusUp`, which includes `down` with nothing to revert | integration |
| AC-008-04 | `TestAC_008_04_AllowedValues` | integration |
| AC-008-05 | `TestAC_008_05_IdempotencyKeys` | integration |
| AC-008-06 | `TestAC_008_06_DeleteTask` | integration |
| AC-008-07 | `TestAC_008_07_Failures` | unit |
| AC-008-08 | `test_ac_008_08_stale_generated_code` in `tests/repo`: a changed query in a temporary copy makes `make check-generate` fail | repository check |

Also: `TestMigrationFailureLeavesNothing` (a broken migration made in the test leaves no table), and
a run of `GetTask` against the real schema, to prove that the generated types work with pgx.

## Commits

On branch `feat/008-migrations-schema`:

1. `docs: add spec, plan, tasks, ADR-0080 and ADR-0081 for 008`
2. `test(db): add migration and schema tests`
3. `feat(db): add migrations, initial schema and sqlc setup`

## Risks and rollback

- Compiling sqlc takes several minutes the first time and in CI, because there is no cache.
- pgx has to read and write the standard library `uuid.UUID`; the `GetTask` run checks it.
- `aion migrate down` deletes data. There is no confirmation prompt, as it runs unattended.
- Rollback: revert the squash commit; locally, `make dev-deps-reset` empties the database.
