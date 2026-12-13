# 029 — Plan

## Modules and layers touched

- `execution` (it owns the workers, ARCHITECTURE section 4):
  - domain: `Worker`, `WorkerStatus`, the limit of a lost worker.
  - ports: `WorkerRegistry`.
  - app: `Presence` (what a worker does: register, beat, drain, stop) and `LostDetector` (what the
    scheduler does); `Runner` counts its running attempts.
  - adapters/postgres: the queries and methods of the registry.
  - `module.go`: the public names.
- `shared/config`: `AION_WORKER_RETENTION`.
- `cmd/aion`: the worker runs inside the presence; the scheduler gets a third loop.
- `.env.example`, `docs/SPEC.md` (settings table), `tests/repo/test_skeleton.py` (list of variables),
  README.

No migration: the table `workers` and its index `(status, last_heartbeat_at)` exist since 00001.

## Domain changes (entities, states, errors)

- `execution/domain.Worker{ID, Runtime, Host, Queues, Concurrency, Status, LastHeartbeatAt,
  RunningCount, StartedAt}` and `WorkerStatus` = `active | draining | lost | stopped`.
- `LostBefore(now, interval, misses) time.Time`: `now - interval × misses`. A worker is lost when its last
  heartbeat is strictly before that instant, so one at exactly the limit is alive.

## Ports (new/changed interfaces)

`execution/ports.WorkerRegistry`:

- `Register(ctx, Worker) error`: inserts the row, or replaces it when the id exists.
- `Beat(ctx, id, status, at, running) (previous WorkerStatus, found bool, err error)`: stores the time and
  the count, and `status` unless the row is `stopped`; it tells the status it had.
- `SetStatus(ctx, id, status, at, running) error`: for `draining` and `stopped`.
- `MarkLost(ctx, before) ([]LostWorker, error)`: the `active` and `draining` rows with a last heartbeat
  before `before` become `lost`; it returns their ids and last heartbeats.
- `DeleteOlder(ctx, before) (int, error)`: deletes the `lost` and `stopped` rows with a last heartbeat
  before `before`.

`ports.Dispatcher` (spec 018) is reused: the detector is another loop of the relay.

## Application

- `Presence` (`NewPresence(PresenceConfig{Registry, Worker, Interval, Running func() int, Clock, Logger})`):
  - `Run(ctx, work func(context.Context) error) error`: registers (an error is logged and the worker goes on: its heartbeats register it when the database is back), starts the
    heartbeat in its own goroutine, runs `work`, and when `ctx` ends changes the status to `draining`; when
    `work` returns it stops the heartbeat and saves `stopped` with count 0 (with a context that the stop
    does not cancel and the save timeout of the runner). Errors after the registration are logged.
  - `beat`: calls `Beat` with the current status and `Running()`; `found == false` registers the worker
    again; `previous == lost` logs `worker back`; an error logs a warning and the next beat tries again.
  - The pieces `Register` and `Beats(ctx)` are also public for the tests of the crash.
- `LostDetector` (`DispatchBatch(ctx, limit) (int, error)`): calls `MarkLost(LostBefore(...))`, logs
  `worker lost` for each one, then `DeleteOlder(now - retention)`, and returns how many rows it changed.
  A relay with `Name: "workers"` and `Poll = AION_HEARTBEAT_INTERVAL` runs it.
- `Runner.Running() int`: an atomic counter around the part of `Run` that does the attempt.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`db/queries/workers.sql` (a new file in the `execution` block of `sqlc.yaml`):

- `UpsertWorker` (insert … on conflict (id) do update).
- `BeatWorker`: one statement that locks the row, reads its status and updates the time, the count and the
  status (`stopped` stays `stopped`); no row returns no result.
- `SetWorkerStatus`, `MarkWorkersLost` (`update … returning id, last_heartbeat_at`; two schedulers cannot
  mark the same row because the second one sees `lost` after the lock), `DeleteOldWorkers`.

`execution/adapters/postgres` gets the methods of `WorkerRegistry`. No HTTP route, no Redis key.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Configuration

`AION_WORKER_RETENTION`, default `24h`, a positive duration (same parser as the other durations; an
invalid value stops the start and names the variable). `AION_HEARTBEAT_INTERVAL` and
`AION_HEARTBEAT_MISSES` already exist and are already validated.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

Logs with `worker_id`: `worker registered`, `worker lost` (with `last_heartbeat_at`), `worker back`,
`worker stopped`, `worker deleted` (count), and warnings `heartbeat failed` and `worker status not saved`.
The metric `aion_workers` and the events of the workers are spec 033 and 034.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02 | unit tests of `Presence` with a fake registry and clock (the fields of the row, the time and the count of each beat); integration test: the real worker role leaves its row and beats |
| 03 | unit test: a failing registry does not stop `Presence`, the next beat works, a missing row is registered again; integration test with a worker whose database is cut |
| 04 | unit test: a runner that is busy does not delay `Beat` (the beat does not take the lock of the runner) |
| 05, 06 | unit tests of `LostDetector` and `LostBefore` (the limit, both statuses, `stopped`, back to `active`); integration tests on PostgreSQL |
| 07 | integration test: the tasks and executions are identical before and after the detector |
| 08 | unit test of the order `active` → `draining` → `stopped`; integration test with the real role stopped; a stop with the database down ends and logs |
| 09, 10 | integration tests: retention by status and age; two detectors in parallel |
| 11 | configuration tests for the three variables |
| 12 | integration test: a live worker role next to a worker whose heartbeats stop without a stop (`Register` and `Beats` of `Presence`): only the second one becomes `lost` |

## Risks and rollback

- A worker that cannot reach the database for the limit is marked `lost` while it still runs jobs; its
  next heartbeat brings it back, and its jobs are not touched (ADR-0113).
- The clocks of the hosts have to agree within a few seconds (ADR-0114).
- Rollback: revert the pull request; the rows stay in the table and nothing reads them.
