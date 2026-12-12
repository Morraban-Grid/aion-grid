# 024 — Plan

## Modules and layers touched

`tasks` (domain: none, the transition `Release` exists; app: `Releaser`, `Attempts.begin`; ports;
the postgres adapter and one query), `execution` (the relay loop gets a name for its log line),
`db/migrations` (one index), `cmd/aion` (the scheduler runs two loops) and `README.md`.

## Domain changes (entities, states, errors)

None. `Task.Release(now)` already moves `scheduled` to `queued` and refuses a task whose
`process_at` has not come.

## Ports (new/changed interfaces)

- `tasks/ports.ScheduleReader`: `ClaimDue(ctx, now, limit) ([]domain.Snapshot, error)`. It returns up to
  `limit` tasks that are `scheduled` with `process_at <= now`, oldest first, locked for the
  transaction and skipping the ones that another transaction holds.
- `TaskRepository.UpdateStatus` (spec 012) saves the new status.

## Application

- `tasks/app.Releaser`: one round, in one transaction: claim the due tasks, apply `Release` to each,
  save the status and write the audit entry (`release`, `scheduled` to `queued`, actor `scheduler`).
  It logs `task released` with the `task_id` only, and publishes nothing, because the broker already
  holds the job with its time. It returns how many it released. A database error saves nothing.
- `Attempts.begin` (spec 019): a `scheduled` task whose `process_at` has not come, or one the worker has
  no handler for, still returns `ActionWait`. A `scheduled` task that is due is released inside the
  same transaction (audit `release`, actor `worker`) and then started as any `queued` one.
- `execution/app.Relay` loops over anything with `DispatchBatch`. `RelaySettings.Name` (default
  `outbox`) fills the log line `"<name> round failed"`, so the second loop is told apart in the logs.
  The `tasks` module hands the releaser over as an `execution.Dispatcher`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- Query `ClaimDueScheduled` in `db/queries/tasks.sql`: `select ... from tasks where status =
  'scheduled' and process_at <= $1 order by process_at, id limit $2 for update skip locked`;
  `make generate` creates the Go code.
- `taskspg.Repository.ClaimDue` uses it.

## Data changes (migrations)

`00002_scheduled_process_at_index.sql`: `create index tasks_scheduled_process_at_idx on tasks
(process_at) where status = 'scheduled'`. A partial index, so it only has the tasks that wait. The
`down` step drops it.

## API / contract changes (openapi.yaml, proto)

None.

## Configuration

None. The scheduler runs the releaser every `AION_OUTBOX_POLL` and takes `AION_OUTBOX_BATCH` tasks at
most, as the outbox relay does; after a failed round it waits one second.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

`task released` (info, `task_id`), and the `scheduled round failed` warning with the error. No
payload in any log.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02 | unit tests of `Releaser` with fake ports (released, not yet due, audit entry, nothing published) and an integration test with a scheduler and the real database |
| 03, 04 | unit tests of `Attempts.Begin` (due, not due, no handler) and an integration test with a worker and no scheduler |
| 05 | integration test: two rounds of the releaser at once against the real database release each task once; a cancelled task is left alone |
| 06 | integration test through the API: `process_at` a few seconds ahead, with scheduler and worker, `chaos.run`; checks the states and that it did not run before its time |
| 07 | unit test of the loop with a failing round (logged, then released when it works) |
| migration | the schema test of spec 008 sees the new index |

## Risks and rollback

- The clock of the database host and of the broker can differ by a little. A job that reaches a worker
  a moment early waits (AC-024-04), and the scheduler uses the clock of its own process, as the rest
  of the system does.
- Rollback is reverting the pull request and its migration; tasks already `scheduled` would again
  wait without running, as before this feature.
