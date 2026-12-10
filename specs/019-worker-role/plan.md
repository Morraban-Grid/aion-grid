# 019 — Plan

## Modules and layers touched

`execution` (domain, ports, app: `Runner`; adapters: Asynq server, postgres writer; `module.go`),
`tasks` (app: `Attempts`; ports; postgres adapter; `module.go`), `cmd/aion` (the role `worker`),
`db/queries`, the generated code and `README.md`. No migration and no new dependency.

As in spec 018, `execution` cannot import `tasks`: what changes a task lives in `tasks`, and what
runs handlers lives in `execution`.

## Domain changes (entities, states, errors)

- `tasks/domain`: no new state or transition. `Start`, `Succeed`, `FailRetryable`, `FailPermanent`,
  `Requeue` and `BackoffElapsed` already exist.
- `execution/domain`: `Handler` input and `Result` (JSON and references); the outcomes of an
  execution as constants.

## Ports (new/changed interfaces)

- `execution/ports.Handler`: `Handle(ctx, Input{TaskID, Type, Payload, Attempt}) (Result, error)`.
- `execution/ports.Attempts`, satisfied by `tasks`:
  - `Begin(ctx, taskID, workerID) (Start, error)`: says whether to run, drop or wait, and gives the
    execution id, the attempt number, the timeout and the payload.
  - `Finish(ctx, Start, Ending) (Next, error)`: saves how it ended and says whether the job is done
    or has to be retried.
- `execution/ports.ExecutionWriter`: `Open`, `Close`, `FindOpen`, `Count` by task. It joins the
  transaction of the context.
- `tasks/ports.TaskRepository` gains `GetForUpdate(ctx, id)` and `UpdateExecution(ctx, task)`
  (status, attempt count, result, references, last error and times).

## Application

- `tasks/app.Attempts`, in one transaction each, with the task row locked:
  - `Begin`: `queued` starts; `retrying` goes through `BackoffElapsed`; `running` closes the open
    execution as `lost`, then `Requeue` and `Start`; `scheduled` or `pending` waits; a finished or
    missing task is dropped. The attempt number is the count of stored executions plus one.
  - `Finish`: it only saves if the execution of this attempt is still open, so a worker that was
    taken for dead cannot overwrite a newer attempt. An invalid result gives `FailPermanent`.
  - Audit entries with the actor `worker`.
- `execution/app.Runner.Run(ctx, Delivery) Verdict`, with the verdicts `Done`, `Retry`, `Wait`
  (no handler, not ready, or the database failed) and `Requeue`:
  - runs the handler under its own context with the timeout of the task, recovering panics;
  - stops waiting when the timeout passes, even if the handler ignores it;
  - `Drain(ctx)` waits for the running handlers; when its time ends it cancels them and records
    `requeued`. Saving uses a context that the stop does not cancel.
- `execution/app` cuts the error text to 4 KiB.

## Adapters (HTTP, DB, queue, storage)

- `execution/adapters/asynq`:
  - `Server` on the Redis client of the process, with the four `go.*` queues, their weights and the
    concurrency. It decodes the envelope; a damaged one is archived and logged.
  - Verdicts: `Done` acknowledges; `Retry` returns an error that counts, with the default delay;
    `Wait` returns one that does not count, with 10 s; `Requeue` the same with no delay. A lost
    lease does not count either.
  - `Broker.Enqueue` publishes `MaxRetry + 1` and `Timeout + 30 s` (ADR-0102).
  - Stop: stop taking jobs, `Drain` with the grace minus 5 s, then shut the server down.
  - The log of Asynq goes to `slog`.
- `execution/adapters/postgres`: the writer of executions.
- `tasks/adapters/postgres`: `GetTaskForUpdate` and `UpdateTaskExecution`.

## Migrations

None: the table `executions` exists since spec 008.

## Configuration

`AION_WORKER_CONCURRENCY`, `AION_QUEUE_WEIGHTS` and `AION_SHUTDOWN_GRACE` already exist. The delays
are options of the server with the values above, so that tests can shorten them.

## Test plan (map each AC to tests)

| AC | Tests |
|---|---|
| 01 to 11 and 14 | unit tests of `Attempts` and `Runner` with fakes, and `TestAC_019_xx_*` in `cmd/aion` with PostgreSQL and Redis |
| 12 | integration test with jobs in the four queues and a handler that counts how many run at once |
| 13 | `Drain` unit tests and a SIGTERM integration test |
| 15 | integration test of each role, with a job in `py.default` that stays |

`cmd/aion` gets the handlers from one variable, empty until spec 021, which the tests replace. A dead
worker (AC-019-09) is simulated with a `running` task and its open execution, because the broker takes
more than a minute to take a job back.

## Dependencies added (exact versions)

None.

## Risks

- A handler that ignores its context keeps running after its attempt was recorded as failed. Spec 026
  decides what else to do.
- A task that kills the worker process is repeated without spending retries, as the design says.
  Spec 029 (lost workers) is where a limit would go.
- If the database fails after a handler finished, its result is lost and it runs again.
- After a real crash the broker takes about a minute and a half to deliver the job again; the target
  of 60 s (NFR-005) belongs to spec 029.
