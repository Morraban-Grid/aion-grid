# 012 — Plan

## Modules and layers touched

`tasks` (domain, ports, app, adapters, `module.go`), `audit` (all layers, first use),
`shared/kernel`, `shared/api`, `shared/database`, `cmd/aion`, `api/`, `db/queries`.

## Domain changes (entities, states, errors)

- `tasks`: `OutboxEvent{ID, TaskID, Kind, CreatedAt}` with kind `enqueue`.
- `audit`: `Entry{Entity, EntityID, Action, FromState, ToState, Actor, Reason, At}`.
- `shared/kernel`: new error kind `content_too_large` (ADR-0090).

## Ports (new/changed interfaces)

- `tasks/ports`: `TaskRepository{Insert, FindKey, ClaimKey}`, `OutboxWriter{Add}`,
  `Transactor{WithinTransaction}`.
- `audit/ports`: `Repository{Append}`.
- `tasks/app`: `Auditor{Record(ctx, audit.Entry)}`, satisfied by the `audit` module.

## Application

`Submit(command)`:

1. Check type, payload and options with the registry (spec 011).
2. With a key: look it up. If it is live, compare the hash and return the original task (replay)
   or a conflict.
3. In one transaction: insert the task, the outbox event and the audit entry (`submit`, to
   `pending`, actor = client), and claim the key until now + `AION_IDEMPOTENCY_TTL`. Claiming
   inserts the key, or replaces an expired one.
4. If another request claimed the key first, the transaction is rolled back and step 2 is repeated.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `tasks/adapters/http`: `POST /api/v1/tasks`. Before the generated handler, the adapter reads the
  body itself (size limit, content type, JSON object, unknown fields and kinds, key format) and
  computes the hash of ADR-0089: SHA-256 of the JSON re-encoded with sorted object fields and
  numbers as written.
- `tasks/adapters/postgres`: sqlc queries to insert the task and the outbox event and to find and
  claim keys. A data error of PostgreSQL (class 22, such as a NUL character) on insert becomes
  invalid input on `payload`.
- `audit/adapters/postgres`: sqlc query to insert an entry.
- `shared/database`: `InTransaction(ctx, pool, fn)` and the lookup of the context transaction
  (ADR-0091).
- `shared/api`: row `content_too_large` → 413; `Register` accepts the middlewares of the modules.
- `cmd/aion`: role `api` builds the repositories, the `audit` module and the `tasks` module.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

`POST /tasks` (`submitTask`, no security): header `Idempotency-Key`; body `SubmitTask`
(`type`, `payload`, `priority`, `process_at`, `timeout_seconds`, `max_retries`; no other
properties); responses 202 and 200 with `SubmittedTask{id, status}`, and problems 400, 409, 413,
422 and default. The schema `Status` lists the 9 states.

## Build and CI

- `.go-arch-lint.yml`: `shared-database` allowed for `tasks-adapters` and `audit-adapters`; each
  also lists itself, to import its generated code (found while implementing).
- `api/schemathesis.toml`: ADR-0092, decided while implementing.
- `sqlc.yaml`: a second output for `audit`.
- `README.md`: how to submit a task.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

One log line `task submitted` with `task_id` and `type`; never the payload or the key.

## Test plan (unit / integration / contract / E2E per AC)

Unit tests use fakes of the ports; integration tests run the `api` role against PostgreSQL 18.

| AC | Test | Level |
|---|---|---|
| AC-012-01 | `TestAC_012_01_Submit` | integration |
| AC-012-02 | `TestAC_012_02_AllOrNothing` (each write made to fail in turn) | integration |
| AC-012-03 | `TestAC_012_03_Invalid` | unit and integration |
| AC-012-04 | `TestAC_012_04_UnreadableBody` | unit |
| AC-012-05 | `TestAC_012_05_TooLarge` | unit |
| AC-012-06 | `TestAC_012_06_Replay` | unit and integration |
| AC-012-07 | `TestAC_012_07_DifferentData` | unit and integration |
| AC-012-08 | `TestAC_012_08_ExpiredKey` | unit and integration |
| AC-012-09 | `TestAC_012_09_Concurrent` | integration |
| AC-012-10 | `TestAC_012_10_BadKey` | unit |
| AC-012-11 | `TestAC_012_11_DatabaseDown` | unit |
| AC-012-12 | `TestAC_011_09_Contract`, now with a migrated PostgreSQL | integration |

## Commits

On branch `feat/012-submit-task`:

1. `docs: add spec, plan, tasks, ADR-0089 to ADR-0091 for 012`
2. `test(tasks): add task submission tests`
3. `feat(audit): add the audit log writer`
4. `feat(tasks): add task submission with outbox and idempotency`

## Risks and rollback

- Schemathesis may expect any body that fits the contract to be accepted, while the payload rules
  depend on the task type. The contract is made as precise as it can be; no check is turned off
  without asking the owner.
- Nothing publishes the outbox yet, so events accumulate until spec 018.
- Rollback: revert the squash commit. Stored tasks can stay.
