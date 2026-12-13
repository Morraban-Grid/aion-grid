# 032 — Plan

## Modules and layers touched

- `audit` (read side, new):
  - ports: `Reader` (`List`) and the `Purger` method `DeleteBefore`.
  - app: `Log` (`List` with filters and cursor).
  - adapters: `postgres` (list and delete queries), `http` (the handler of `GET /audit`).
  - `module.go`: the handler, the scope and the constructors.
- `tasks`:
  - domain: the task type `system.retention` (runtime `go`, schema `{}`).
  - ports and `postgres` adapter: `DeleteEndedTasks`, `DeletePublishedEvents`, `DeleteExpiredKeys`, in batches.
  - `module.go`: the type goes in the registry of every role.
- `execution`:
  - ports: `Retention`, what the handler needs to delete.
  - app: the handler `Retention`.
  - `module.go`: `RetentionHandler`.
- `scheduling`: the protection of the `system.` schedules (domain rule and `Schedules` checks).
- `identity`: the scope `audit:read`.
- `cmd/aion`: the audit handler joins the API; the worker has the handler `system.retention`; `retentionStore`
  joins the repositories of `tasks` and `audit` for the handler.
- `db/migrations`: `00005_audit_retention.sql`; `db/queries/audit.sql` (new) and `db/queries/tasks.sql`;
  `sqlc.yaml`.
- `api/openapi.yaml` and generated code, README, `docs/ARCHITECTURE.md`, `tests/repo` if a list of files changes.

Import direction: `execution` does not import `tasks` or `audit`; the composition root passes the store. The
arch-lint file gets `identity` for `audit-adapters` and `audit` (as it has for the others).

## Domain changes (entities, states, errors)

- `scheduling/domain`: `IsSystem(name)` and `Schedule.ProtectedChange(patch)`: the fields of a system schedule that
  may not change (`name`, `task_type`, `payload`, `priority`); a value equal to the stored one is not a change.
- `tasks/domain`: `Retention(defaultMaxRetries)` task type: runtime `go`, priority `low`, default timeout 10 minutes,
  maximum 1 hour, schema `{"type":"object","additionalProperties":false}`.
- `execution/domain`: `RetentionResult{Tasks, AuditEntries, OutboxEvents, IdempotencyKeys int}` with its JSON.
- `audit/domain`: `Filter{Entity, EntityID, Action, Actor *string; From, To *time.Time}`.

## Ports (new/changed interfaces)

- `audit/ports.Reader`: `List(ctx, Filter, after *Position, limit) ([]Entry, error)`; `Position{At, ID}`.
- `audit/ports.Repository` gets `DeleteBefore(ctx, before, limit) (int, error)` (joins no transaction: each batch is its own).
- `tasks/ports.RetentionRepository`: `DeleteEndedTasks(ctx, before, limit)`, `DeletePublishedEvents(ctx, before, limit)`,
  `DeleteExpiredKeys(ctx, now, limit)`, each returning the rows deleted.
- `execution/ports.Retention`: the four deletes with the same signatures (`DeleteAuditEntries` for the audit one).

## Application

- `audit/app.Log.List`: limit 1 to 200 (default 50), cursor with `kernel.EncodeCursor(at, id)`; asks for one more row to
  know whether there is a next page; returns the entries without any task data; filter times must be in order.
- `execution/app.Retention.Handle(ctx, input)`: payload must be `{}` (a payload with anything is permanent error);
  `before = now - AION_RETENTION_DAYS`; for each kind in the order tasks, audit, outbox, keys: delete batches of 1000
  until a batch deletes less than 1000, checking `ctx.Err()` between batches (a cancelled context returns the
  error, the work done stays); the result JSON and the log `retention done` carry the four numbers; a database error
  is a normal (retryable) error.
- `scheduling/app.Schedules`: `Patch` and `Delete` of a system schedule: 409 when a protected field changes or on delete
  (ADR-0119); `Pause`, `Resume` and a change of `cron_expr`/`timezone` are as for any schedule.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `GET /audit` handler in `audit/adapters/http`; `Scopes()` lists it with `audit:read`.
- `db/queries/audit.sql`: `ListAudit` (nullable filters with `sqlc.narg`, `(at, id) < (after)` for the cursor, order
  `at desc, id desc`), `DeleteAuditBefore` (`delete ... where id in (select id ... where at < $1 limit $2)`).
- `db/queries/tasks.sql`: `DeleteEndedTasks` (`status in ('succeeded','failed','dead','cancelled') and updated_at < $1`,
  limited, with `for update skip locked` in the subquery), `DeletePublishedEvents` (`published_at < $1`),
  `DeleteExpiredKeys` (`expires_at < $1`).

## Data changes (migrations)

`00005_audit_retention.sql`:
- `create index audit_log_at_id_idx on audit_log (at desc, id desc)`;
- `create index tasks_ended_updated_at_idx on tasks (updated_at) where status in ('succeeded','failed','dead','cancelled')`;
- `insert into cron_schedules` the schedule `system.retention` with a fixed ID, `0 3 * * *`, `UTC`, type
  `system.retention`, payload `{}`, priority `low`, not paused, `next_fire_at` the next 03:00 UTC (computed in SQL).
Down: delete that row and drop the two indexes. The migration tests (`AC_008_03`, the schema test) are updated for five
migrations, and the tests of spec 031 that count schedules ignore the `system.` ones.

## API / contract changes (openapi.yaml, proto)

`GET /audit` (`listAudit`, scope `audit:read`) with the query parameters `entity`, `entity_id`, `action`, `actor`, `from`,
`to`, `limit` and `cursor`, and the schemas `AuditEntry` and `AuditPage`. Its 422 is declared and added to
`api/schemathesis.toml` like the other lists (cursor and time order cannot be said in the contract). The 409 of the
schedule operations is already declared for `PATCH`; it is added for `DELETE`.

## Configuration

None new: `AION_RETENTION_DAYS` exists since spec 006 and is read by the worker.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

Log `retention done` with `tasks`, `audit_entries`, `outbox_events`, `idempotency_keys` and the days; a failed batch logs the
error through the runner. No row content is logged. Metrics are spec 051.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01–03 | unit tests of `Log.List` with a fake reader (filters, order, cursor, limits, time order); HTTP tests of the answers; integration tests through the API with real entries, equal times and every filter |
| 04 | the scopes table test gets `GET /audit`; integration test of 401 and 403 |
| 05 | integration test with the database down; the contract test |
| 06 | unit test of the registry; `GET /task-types` lists it; the worker has the handler (`TestAC_007_02`, handlers test) |
| 07 | schema test of the migration (the row, the next tick, the indexes), `AC_008_03` down one step at a time |
| 08 | unit tests of the domain rule and of `Schedules`; integration tests through the API (409 and 200 cases) |
| 09–11, 14 | unit tests of the handler with a fake store (order of kinds, batches of 1000 with a small batch size in the test, cutoff, days read at run time); integration test with real rows of every status and age |
| 12 | unit test of the result and the log |
| 13 | unit test with a cancelled context between batches; integration test: stop the worker during a long run, rows left are consistent |
| 15 | integration test: the schedule is made due, the scheduler creates the task for `cron:system.retention`, the worker runs it and it deletes the old rows and not itself |

## Risks and rollback

- Deleting rows cannot be undone; the cutoff is checked in unit and integration tests and the batches never touch tasks that
  have not ended.
- A very large table makes the first run long; it is split in batches and can be stopped between them.
- The queries on `outbox_events.published_at` and `idempotency_keys.expires_at` have no index: they run once a day on tables
  that the job keeps small; an index can be added later if needed.
- Rollback: revert the pull request and run the `down` step (the schedule row is removed, the data already deleted stays deleted).
