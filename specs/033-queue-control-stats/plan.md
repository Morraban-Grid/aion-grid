# 033 — Plan

## Modules and layers touched

All the new code is in `execution`, which owns the Asynq broker and the `workers` table; the
architecture document gives the "stats" to `platform`, but that module has no access to either (and would
need both adapters), so the stats stay where their data is.

- `execution`:
  - domain: `QueueStats` (name, runtime, priority, weight, paused, depth, processed and failed today, latency) and
    `AllQueues(weights)`, the eight queues in their fixed order; `WorkerFilter`.
  - ports: `QueueControl` (`Stats`, `Pause`, `Resume`) and `WorkerLister` (`List`).
  - app: `Queues` (`List`, `Pause`, `Resume` with the audit entry) and `Workers` (`List` with filters and cursor).
  - adapters: `asynq` (`Control`, on `Inspector`), `postgres` (the `ListWorkers` query), `http` (the handler of
    the three operations and their scopes).
  - `module.go`: the constructors, the handler and `Scopes()`.
- `identity`: the scopes `queues:read`, `queues:write` and `workers:read`.
- `cmd/aion`: the handler joins `apiServer`; the scopes join the middleware; the API role gets a `Control` on its
  Redis client.
- `.go-arch-lint.yml`: `execution` and `execution-adapters` may use `identity` (as `audit` does).
- `api/openapi.yaml` and generated code, README, `docs/ARCHITECTURE.md` §8, `api/schemathesis.toml`.

Import direction: `execution/app` uses `audit` through its public `module.go` (allowed already).

## Domain changes (entities, states, errors)

- `execution/domain.QueueStats` and `Depth{Pending, Active, Scheduled, Retry, Archived int}`; `StatsOf(queue, weight)`
  is a zero value with `Paused` false.
- `execution/domain.ParseQueue(name)` returns the queue of the eight or `ErrUnknownQueue` (a `kernel` not-found error).
- `execution/domain.WorkerFilter{Status, Runtime *string}`, with the valid statuses and runtimes.

## Ports (new/changed interfaces)

- `execution/ports.QueueControl`: `Stats(ctx, queue Queue) (QueueStats, error)`, `Pause(ctx, queue)`, `Resume(ctx, queue)`;
  `Pause` and `Resume` return the state the queue had before (`wasPaused bool`) so the audit entry is exact.
- `execution/ports.WorkerLister`: `List(ctx, WorkerFilter, after *Position, limit) ([]Worker, error)`; `Position{StartedAt, ID}`.

## Application

- `Queues.List`: for the eight queues, `Stats`; a queue that Redis does not know (`asynq.ErrQueueNotFound`) is the zero
  stats; any other error is `unavailable` (503).
- `Queues.Pause/Resume(ctx, name, actor)`: `ParseQueue` (404), call the control, read the stats, record the audit entry
  with `from_state`/`to_state` `active`/`paused` and the actor; an audit error is returned as it is (500) and the state
  stays (ADR-0120). `Pause` of a queue Asynq does not know yet first makes it known by the pause itself (Asynq
  creates the flag even if the queue is empty).
- `Workers.List`: filter check (every wrong field named), limit 1 to 200 (default 50), cursor
  `kernel.EncodeCursor(started_at, id)`, one extra row to know the next page.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `GET /queues` (`listQueues`), `POST /queues/{name}/pause` (`pauseQueue`) and `/resume` (`resumeQueue`),
  `GET /workers` (`listWorkers`); schemas `Queue`, `QueueDepth`, `QueueList`, `Worker`, `WorkerPage`.
- `asynq.Control` uses `Inspector.GetQueueInfo` (maps `Size`, `Active`, `Pending`, `Scheduled`, `Retry`, `Archived`,
  `ProcessedTotal`/`Processed` and `Failed` of the day, `Latency`, `Paused`), `PauseQueue` and `UnpauseQueue`. The
  Redis errors become `kernel.KindUnavailable`; the cause is kept for the logs only.
- `db/queries/workers.sql`: `ListWorkers` (nullable `status` and `runtime` with `sqlc.narg`,
  `(started_at, id) < (after)`, order `started_at desc, id desc`).
- Redis keys: those of Asynq (`asynq:{queue}:paused`); no key of ours.

## Data changes (migrations)

None. `workers (status, last_heartbeat_at)` already exists; the list orders a small table.

## API / contract changes (openapi.yaml, proto)

Four operations, with scopes `queues:read`, `queues:write` and `workers:read`. `{name}` is a plain string with a
pattern (`^[a-z]+\.[a-z]+$` is not used: any text is allowed and unknown names are 404, AC-033-07), so
`api/schemathesis.toml` gets the 404 and 422 of these operations among the expected statuses. The table of scopes and
the description of `bearerAuth` list the new scopes.

## Configuration

None new. The weights of the queues come from the config that the worker already has (`AION_QUEUE_WEIGHTS`
or its defaults); the API role reads the same setting.

## Dependencies added (exact versions, license)

None (Asynq v0.26.0 and go-redis are already in use).

## Observability (metrics, logs, spans)

Log `queue paused` and `queue resumed` (queue, actor, `was_paused`). No metrics here (spec 051).

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02 | unit tests of `Queues.List` with a fake control (order, zeros for unknown queues, 503); integration test with a real Redis that publishes tasks to several queues and checks every number and the latency |
| 03–05 | integration test with a real Redis and a worker: pause, publish, nothing runs, resume, it runs; restart of the control keeps the flag; other queue unaffected |
| 06, 07 | unit tests of `Queues.Pause/Resume` (idempotence, unknown names with odd characters, nothing written to audit); HTTP tests |
| 08, 13 | unit tests with a fake audit (entry fields, equal states on repeat, audit error → error and state kept, repeat writes it); integration test reads `GET /audit` |
| 09, 10 | unit tests of `Workers.List` (filters, limits, cursors); integration test with real worker rows, equal times and every filter |
| 11 | the scopes table test gets the four routes; integration tests of 401 and 403 |
| 12 | integration tests with Redis down and with the database down; the contract test |

## Risks and rollback

- Pausing a queue stops all the work of that priority at once: it needs the write scope, and every call is audited.
- Asynq counts `processed` and `failed` per day in UTC; the API reports them as they are, not a rate.
- A queue paused when Redis is flushed is active again; documented in ADR-0120 and the README.
- Rollback: revert the pull request; queues paused with it stay paused in Redis until `asynq` unpauses them, so
  document `aion`'s resume call or `redis-cli del asynq:{go.default}:paused` in the README.
