# 018 — Plan

## Modules and layers touched

`tasks` (domain: `Restore`; ports; app: `Dispatcher`; postgres adapter; `module.go`), `execution`
(ports, app: `Relay`; `module.go`), `cmd/aion` (the role `scheduler`), `db/queries/tasks.sql` and the
generated code, `README.md`. No migration and no new dependency.

The dependency between modules already goes from `tasks` to `execution` (`tasks` uses its public API).
Go does not allow the contrary, so the work is split as follows: the part that changes a task lives in
`tasks`, and the loop that polls and stops lives in `execution`, which knows nothing about tasks.

## Domain changes (entities, states, errors)

- `tasks/domain`: `Restore(Snapshot) *Task`, to load a stored task and apply its transitions. It does
  not validate the state; the repository only gives what it stored. `Publish` (pending to queued or
  scheduled) already exists and is the only way to change the state.
- No new state and no new error kind.

## Ports (new/changed interfaces)

- `tasks/ports.OutboxReader`:
  - `ClaimEnqueue(ctx, limit int) ([]ClaimedEvent, error)`, with `ClaimedEvent{Event OutboxEvent; Task
    Snapshot}`. It returns unpublished `enqueue` events with their tasks, oldest first, locked until
    the end of the transaction of the context.
  - `MarkPublished(ctx, eventID kernel.ID, at time.Time) error`.
- `tasks/ports.TaskRepository` gains `UpdateStatus(ctx, task Snapshot) error`, which stores the
  status, `updated_at` and `finished_at` of a task.
- `execution/ports.Dispatcher`: `DispatchBatch(ctx context.Context, limit int) (taken int, err error)`,
  what the relay calls each round. It is satisfied by the dispatcher of `tasks`, which `cmd/aion` passes.

## Application

- `tasks/app.Dispatcher{claims, tasks, broker, transactor, audit, registry, clock, log}` with
  `DispatchBatch(ctx, limit)`. In one transaction (the ports join the transaction of the context):
  1. `ClaimEnqueue(limit)`; `taken` is the number of events returned.
  2. For each event: if the task is not `pending`, only `MarkPublished` (AC-018-07). Otherwise build the
     `execution.Job`: queue from the runtime of the type in the registry and the priority; payload, trace id,
     timeout, maximum retries and `process_at` of the task. Call `Broker.Enqueue`.
     - `ErrAlreadyEnqueued` counts as published (AC-018-04).
     - An error of kind `unavailable` ends the loop: the events before it are saved, the rest are left, and
       the error is returned after the commit (AC-018-06).
     - Any other error (a type that the registry does not know, an invalid job) is logged with the task id and
       the event is left; the loop goes on.
     - After a good publish: `Restore(task).Publish(now)`, `UpdateStatus`, `Audit.Record` (action `publish`, from
       `pending` to `queued` or `scheduled`, actor `scheduler`) and `MarkPublished` (AC-018-01, 03).
  3. A database error returns from the function, so the transaction rolls back and nothing is half saved
     (AC-018-10).
- `execution/app.Relay{dispatcher, poll, batch, log}` with `Run(ctx) error`: loops until `ctx` ends. Each
  round calls `DispatchBatch(batch)` with a context that is not cancelled by `ctx`, but has a deadline of the
  shutdown grace, so that a round in progress finishes (AC-018-09). If `taken == batch` it goes on at once
  (AC-018-08); otherwise it waits `poll`; after an error it logs a warning (the error text, never a secret) and
  waits one second instead of `poll`, to avoid a flood of logs.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `db/queries/tasks.sql` (then `make generate`):
  - `ClaimEnqueueEvents`: events joined with their tasks, `where e.published_at is null and e.kind = 'enqueue'
    order by e.created_at, e.id limit $1 for update of e, t skip locked`.
  - `MarkEventPublished`: `update outbox_events set published_at = $2 where id = $1`.
  - `UpdateTaskStatus`: `update tasks set status = $2, updated_at = $3, finished_at = $4 where id = $1`.
- `tasks/adapters/postgres`: `ClaimEnqueue`, `MarkPublished` and `UpdateStatus` on `Repository`, using the
  connection of the transaction in the context (as the other methods do).
- The Asynq broker of spec 017 is used as it is.

## Data changes (migrations)

None. The index `outbox_events_unpublished_idx` (on `created_at` where `published_at is null`) already
serves the claim query.

## Composition (`cmd/aion`)

For the role `scheduler`: `tasks.NewDispatcher(settings, deps)` with the postgres repository, the audit
module, the clock, and `asynqadapter.NewBroker(redisClient)`; `execution.NewRelay(dispatcher, poll, batch,
logger)`. `serve` starts `relay.Run(ctx)` next to the HTTP server and, when the context ends, waits for it
(at most `AION_SHUTDOWN_GRACE`) before the process exits. Other roles do not build it. `NewDispatcher` builds
the same registry as `tasks.New` (one private function), so the runtime of a type is the same everywhere.

## API / contract changes (openapi.yaml, proto)

None.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

- Info `task published` with `task_id`, `queue` and `status`; warn `outbox round failed` with the error;
  error `task cannot be published` with `task_id` for the unknown type. The payload and the Redis address
  are never logged. Metrics of outbox lag belong to the observability specs.

## Test plan (unit / integration / contract / E2E per AC)

Unit tests with fakes (no Docker): `tasks/app/dispatcher_test.go` and `execution/app/relay_test.go`.
Integration tests in `cmd/aion/relay_integration_test.go` (tag `integration`) with PostgreSQL and Redis
containers, a real Asynq inspector to look at the queues, and the `scheduler` role started with `run`.
Events are seeded with SQL when many are needed, and through the API for the first test.

- AC-018-01: `TestAC_018_01_PublishesASubmittedTask` (integration: the API accepts, the scheduler publishes;
  job fields, task `queued`, event marked, audit entry), and `TestDispatchPublishesTheJob` (unit).
- AC-018-02: `TestAC_018_02_QueueOfEachPriority` (integration, four tasks) and `TestDispatchQueues` (unit).
- AC-018-03: `TestAC_018_03_ScheduledTask` (integration: status `scheduled`, the job is in the Asynq scheduled set
  and no server receives it before its time) and a unit test.
- AC-018-04: `TestAC_018_04_AlreadyInTheBroker` (integration: the job is put with the broker first) and a unit test.
- AC-018-05: `TestAC_018_05_TwoRelays` (integration: 200 events, two scheduler roles; 200 jobs, 200 queued tasks,
  200 audit entries, no conflicts).
- AC-018-06: `TestAC_018_06_BrokerDown` (integration: a small TCP proxy in front of Redis that the test closes
  and opens; while closed the tasks stay `pending` and the log has the warning without the password; after it
  opens they are published) and `TestDispatchStopsWhenTheBrokerIsDown` (unit).
- AC-018-07: `TestAC_018_07_TaskNoLongerPending` (integration and unit).
- AC-018-08: `TestRelayTakesBatchesAtOnce` (unit: a full batch is followed at once, a short one waits the poll,
  `limit` equals the setting) and `TestAC_018_08_Settings` (integration: `AION_OUTBOX_BATCH=3` publishes 10 events).
- AC-018-09: `TestAC_018_09_StopsOnSigterm` (integration: SIGTERM, exit code 0, log `stopped`),
  `TestAC_018_09_OnlySchedulerRelays` (integration: the role `api` leaves an event unpublished) and
  `TestRelayFinishesTheRound` (unit).
- AC-018-10: `TestAC_018_10_DatabaseFailureLeavesNothingHalfSaved` (integration: a check constraint on
  `tasks.status` makes the update fail; the event stays unpublished; dropping the constraint lets the next
  round publish it) and a unit test with a failing repository.
- AC-018-11: `TestAC_018_11_OtherKinds` (integration: a `cancel` event stays unpublished).
- Coverage of `tasks/app` and `execution/app` stays at least 80 % (planned above 90 %).

## Risks and rollback

- The call to the broker is made inside the database transaction, so locks are held during that call. The
  batch is small and `Enqueue` has the timeouts of the Redis client; if this ever hurts, the claim can be split
  from the publishing without changing the port.
- An event that always fails (unknown type) is retried every round and logged each time. It cannot happen with
  data that the API accepted; a later spec can add an attempts counter if needed.
- `UpdateStatus` overwrites the status. It is only called under the row lock taken by the claim, so another relay
  cannot change the same task meanwhile.
- Rollback: remove the relay from the role `scheduler`; the events stay in the outbox and nothing is lost.

## Commits

1. `docs: add plan and tasks for 018`
2. `test(tasks): add outbox relay tests`
3. `feat(tasks): publish the tasks of the outbox`
4. `feat(execution): run the relay in the scheduler role`
