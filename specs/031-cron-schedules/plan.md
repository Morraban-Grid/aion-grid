# 031 — Plan

## Modules and layers touched

- `scheduling` (empty until now; its layers get their first code):
  - domain: `Schedule`, its rules and its patch.
  - ports: `ScheduleRepository`, `Calendar` (next tick of an expression), `LeaderLock`, `TaskSubmitter`.
  - app: `Schedules` (the endpoints' use cases) and `Ticker` (what the leader does each poll).
  - adapters: `postgres` (queries and the advisory lock), `cron` (the library), `http` (the handler).
  - `module.go`: the public names, the scopes, the constructors.
- `tasks` (public API only): `module.go` exports a `Submitter` so that another module can check and submit a
  task through the same code as `POST /tasks`.
- `identity`: the scopes `schedules:read` and `schedules:write`.
- `shared/config`: `AION_CRON_POLL`.
- `cmd/aion`: the handler joins the API; the scheduler runs a fourth loop (`cron`).
- `db/migrations`: `00004_cron_schedules_due_index.sql`; `db/queries/schedules.sql`; `sqlc.yaml`.
- `api/openapi.yaml` and generated code, `.env.example`, `docs/SPEC.md` (settings table),
  `tests/repo/test_skeleton.py`, README.

Import direction: `scheduling` imports `tasks` (its public package); `tasks` does not import `scheduling`, so there is
no cycle and `.go-arch-lint.yml` already allows it.

## Domain changes (entities, states, errors)

- `Schedule{ID, Name, CronExpr, Timezone, TaskType, Payload, Priority, Paused, LastFiredAt, NextFireAt}` as a
  snapshot, and a `Schedule` type with the transitions:
  - `New(params, calendar, clock)`: checks the fields that do not need the registry (name, expression, zone, priority),
    and calculates `next_fire_at` unless it is created paused.
  - `Patch`: changes some fields and recalculates `next_fire_at` when the expression or the zone change and the schedule
    is not paused.
  - `Pause()` (`paused` true, `next_fire_at` nil), `Resume(now)` (next tick after now), both idempotent.
  - `Due(now)`: `not paused and next_fire_at <= now`; `OnTime(now)`: at most `LateTolerance` (1 minute) late.
  - `Fired(tick, next)` and `Skipped(next)`.
- Name rules: 1 to 100 characters, not blank, no `system.` prefix (`ReservedPrefix`).
- Errors are the kernel kinds (`KindInvalidInput`, `KindConflict` for a name in use, `KindNotFound`).

## Ports (new/changed interfaces)

- `ports.ScheduleRepository` (joins the transaction of the context): `Insert`, `Get`, `GetForUpdate`, `List(filter)`,
  `Update`, `Delete`, `ClaimDue(now, limit)` (`for update skip locked`), `NameTaken`.
- `ports.Calendar`: `Next(expr, zone string, after time.Time) (time.Time, error)` and `Validate(expr, zone string) error`.
- `ports.LeaderLock`: `Acquire(ctx) (held bool, err error)` (takes the lock if it is free, and checks the connection when it
  is held) and `Release(ctx)`.
- `ports.TaskSubmitter`: `Check(ctx-free, taskType string, payload []byte, priority string) error` and
  `Submit(ctx, SubmitRequest{ClientID, Type, Payload, Priority, Key, BodyHash}) (replayed bool, err error)`.
- `ports.Dispatcher` of `execution` (spec 018) is reused so that the `Relay` runs the ticker like the other loops.
- `Auditor` is the one of the other modules (`audit` public API).

## Application

- `Schedules` (create, get, list, patch, delete, pause, resume): validates with the domain, `TaskSubmitter.Check` and the
  maximum payload; each change is one transaction with its audit entry (`create`, `update`, `delete`, `pause`, `resume`;
  actor = client id; entity `schedule`); `pause` and `resume` write the entry only when the state changes. The list is
  ordered by `(name, id)` with a cursor of those two values.
- `Ticker.DispatchBatch(ctx, limit)`:
  1. `LeaderLock.Acquire`: a scheduler that is not the leader returns 0 (the log says `cron leader` when it changes).
  2. In a loop of at most `limit` rounds, one transaction per schedule: `ClaimDue(now, 1)`; if none, stop.
  3. Late by more than a minute: `Skipped(next after now)` and the log `schedule ticks skipped`.
  4. On time: `TaskSubmitter.Submit` with the client `cron:<name>`, the key `cron:<id>:<tick Unix seconds>` and the body hash of
     type, payload and priority, in the same transaction; `Fired(tick, next after now)`; log `schedule fired`.
  5. A submission rejected as `invalid_input` or `not found` logs `schedule tick failed` and moves on as in 3, with
     no task; any other error rolls the transaction back and ends the round with that error (the relay waits and tries again).
- The `Relay` of the scheduler gets the ticker with `Name: "cron"` and `Poll: AION_CRON_POLL`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `adapters/http`: handlers of the 8 operations of the generated server interface; the client id comes from the principal as
  in the DLQ handlers; `Scopes()` lists the 8 routes with the two scopes.
- `db/queries/schedules.sql` (a new `sqlc.yaml` block, package `internal/scheduling/adapters/postgres/sqlcgen`): insert, get,
  get for update, list by `(name, id)` after a cursor, update, delete, claim due, name taken.
- `adapters/postgres`: the repository, and the lock: a dedicated connection taken from the pool with `pg_try_advisory_lock`
  on the constant key `0x41494F4E43524F4E` ("AIONCRON"); a held lock is checked with a ping of that connection each poll, and
  a broken connection is destroyed, which makes PostgreSQL release the lock.
- `adapters/cron`: the library. An expression is read as `CRON_TZ=<zone> <expr>` with the standard parser (five fields and the
  descriptors), after checking that it has no zone prefix of its own and is not `@every`.

## Data changes (migrations)

`00004_cron_schedules_due_index.sql`: `create index cron_schedules_due_idx on cron_schedules (next_fire_at) where not paused`;
`down`: drop it. The migration test of spec 008 (down one step at a time) and the schema test are updated for four migrations.

## API / contract changes (openapi.yaml, proto)

Seven paths with eight operations (`listSchedules`, `createSchedule`, `getSchedule`, `patchSchedule`, `deleteSchedule`,
`pauseSchedule`, `resumeSchedule`), the schemas `Schedule`, `ScheduleCreate`, `SchedulePatch` and `SchedulePage`, and the parameter
`ScheduleId`. The reads need `schedules:read` and the changes `schedules:write`. The contract test (Schemathesis) may need
the 422 and 409 answers declared for the operations that take a body, as for the DLQ (ADR-0092); the schema is written
to be as strict as the code so that few exceptions are needed.

## Configuration

`AION_CRON_POLL`, default `1s`, a positive duration. It goes in `.env.example`, the settings table of `docs/SPEC.md`, the list of
`tests/repo/test_skeleton.py` and the tests of the configuration.

## Dependencies added (exact versions, license)

- `github.com/robfig/cron/v3` **v3.0.1**, MIT. The parser of cron expressions, with time zones and descriptors. It is stable and
  very widely used, though it has had no release since 2020; it is only used behind `adapters/cron`, so that it can be replaced.

## Observability (metrics, logs, spans)

Logs: `schedule fired` (schedule id, task id, tick), `schedule ticks skipped` (schedule id, tick), `schedule tick failed`
(schedule id, reason), `cron leader` (`acquired` or `lost`). The payload is never logged. Metrics are spec 051.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01–07 | unit tests of `Schedules` with in-memory fakes (every rule, every error, audit entries, pagination) and of the domain; HTTP tests of the answers; integration tests through the API with real tokens |
| 08 | the table of scopes test (`TestScopesOfTheRoutes`) gets the 8 routes; integration test of 401 and 403 |
| 09, 14 | unit tests of `Ticker` (fire, on time, paused, deleted, due at the moment of the lock); integration test: a stored schedule with `next_fire_at` in the past creates one task with its event and audit entry and moves to the next tick |
| 10 | unit tests of the calendar adapter over fixed instants (UTC, `Europe/Madrid` winter and summer) |
| 11 | unit and integration tests of a tick more than a minute late: no task, next in the future |
| 12 | integration tests with two scheduler roles on one database: one fires, the other not; the leader stops (or its connection is killed with `pg_terminate_backend`) and the other fires the next due tick; the lock is free after exit |
| 13 | unit tests of the failed tick (type removed, payload invalid) and of the database error (rolled back, tried again) |
| 15 | configuration tests |
| 16 | integration test with the database down; the contract test of `make test-integration` |
| migration | the schema test sees the index; `AC_008_03` goes down four steps |

## Risks and rollback

- A tick is lost if the scheduler is down for more than a minute around it; that is the decision of ADR-0116.
- The advisory lock lives on one connection: a pool that is too small could starve; the lock takes one connection and the
  pool of the scheduler is sized for it (checked in the integration test with two schedulers).
- Rollback: revert the pull request and run the `down` step; the stored schedules stay in the table.
