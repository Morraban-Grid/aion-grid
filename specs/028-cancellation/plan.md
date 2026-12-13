# 028 — Plan

## Modules and layers touched

- `tasks`: domain (the request of a cancellation), app (a new `Canceller`, `Attempts.begin` and
  `Attempts.finish`, the dispatcher with the `cancel` events), ports, the postgres adapter with its
  queries, the HTTP adapter and the scope table.
- `execution`: the broker port and its Asynq adapter (a signal to cancel what a worker runs), the
  delivery and the runner (the worker hears the signal), the outcome constant.
- `db/migrations`: `00003_task_cancel_requested.sql`.
- `api/openapi.yaml` and the generated code, `cmd/aion` (no new wiring, the dispatcher is already in
  the scheduler), `README.md`.

## Domain changes (entities, states, errors)

- `Snapshot.CancelRequestedAt *time.Time`.
- `Task.RequestCancellation(now)`: only for `running`; sets `CancelRequestedAt` and `UpdatedAt` and keeps
  the state (a `Transition` with the same state before and after). Any other state is a conflict.
  A request already stored is not an error (the use case checks it first).
- `Cancel` and `ConfirmCancellation` (spec 010) are used as they are.
- `OutboxCancel OutboxKind = "cancel"`; `execution.OutcomeCancelled = "cancelled"`.
- Table-driven tests of the transitions gain `RequestCancellation`.

## Ports (new/changed interfaces)

- `tasks/ports.AttemptRepository`: unchanged; it already locks (`GetForUpdate`).
- `tasks/ports.CancelRepository` (joins the transaction): `GetForUpdate`, `UpdateStatus`
  (status, update time, finish time), `UpdateCancelRequested(ctx, task)`.
- `tasks/ports.OutboxReader.ClaimEnqueue` becomes `ClaimEvents`: it claims the unpublished events of
  both kinds, oldest first. The query `ClaimEnqueueEvents` becomes `ClaimOutboxEvents` and drops the
  `kind = 'enqueue'` condition.
- `execution/ports.Broker` gains `Cancel(ctx, taskID string) error`: tells the worker that runs the task
  to cancel its handler; a task that nobody runs is not an error.
- `execution/domain.Delivery` gains `Cancelled <-chan struct{}`, closed when the broker asks to cancel it.

## Application

- `tasks/app.Canceller.Cancel(ctx, id, actor) (Cancellation, error)`, one transaction, the task locked:
  - `pending`, `scheduled`, `queued`, `retrying`: `Task.Cancel`, save, audit `cancel` (actor = client),
    outbox event `cancel`; the answer says `Requested = false`.
  - `running`: if `CancelRequestedAt` is empty, `RequestCancellation`, save, audit `cancel_request`,
    outbox event `cancel`; if it is already set nothing is written; `Requested = true` in both cases.
  - any other state: conflict (409); a task that does not exist: not found (404).
- `Dispatcher.dispatch` handles the two kinds. `enqueue` is as before (specs 018, 027). `cancel`:
  - task `cancelled`: `Broker.Remove(queue, id)`; `ErrActive` is ignored (the worker has it and the
    stored state wins);
  - task `running` with a request: `Broker.Cancel(id)`;
  - any other state: nothing to do. The event is marked published; an unavailable broker stops the
    round as for an enqueue.
- `Attempts.begin`: before the switch on the status, a task with `CancelRequestedAt` set that is
  `queued` or `running` is cancelled and not run: a `running` one first closes its open execution as
  `lost`, then `ConfirmCancellation` (audit `cancel`, actor `worker`, reason "cancellation requested");
  a `queued` one uses `Cancel`. The answer is `ActionDrop`, so the job leaves the broker.
- `Attempts.finish`: if the locked task has `CancelRequestedAt` and the ending is not a valid success
  (an error, a panic, a timeout, a permanent error, an interruption, or a result that cannot be
  stored), the execution is closed with `cancelled` (with the error text), the task goes to `cancelled`
  with `ConfirmCancellation` (audit `cancel`, actor `worker`), and the answer is `NextDone`. A
  valid success keeps the rules of spec 019.
- `execution/app.Runner`: the handler context is also cancelled when `delivery.Cancelled` closes. The
  ending is decided as before (the handler returns an error, or its time ends); the stored request
  decides the final state in `Attempts.finish`. A signal without a stored request (for example a lost
  lease) leaves an ordinary retryable failure.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `api/openapi.yaml`: `POST /tasks/{id}/cancel` (`cancelTask`, `tasks:write`), answers 200 and 202 with
  `Task`, 404, 409, 401, 403, 429, 503 as the other operations.
- `httpadapter.CancelTask`: the client id from the principal (as the DLQ handlers), the task as
  `GET /tasks/{id}` shows it, 200 or 202 by `Requested`.
- SQL: `UpdateTaskCancelRequested`, `ClaimOutboxEvents`; `GetTask` and the `select *` queries return the
  new column, which `snapshotOf` maps.
- `Broker.Cancel` publishes the task id on the Redis channel `aion:cancel`; each `Server` subscribes and closes
  `Delivery.Cancelled` of the job it runs with that id. Asynq's `Inspector.CancelProcessing` is not used: it
  makes Asynq give up the job and deliver it again while the handler still runs (found by the tests).

## Data changes (migrations)

`00003_task_cancel_requested.sql`: `alter table tasks add column cancel_requested_at timestamptz`;
`down`: drop the column. The migration test of spec 008 (`down` one step at a time) and the schema test
are updated for three migrations.

## API / contract changes (openapi.yaml, proto)

One operation. The contract test and the scope table test cover it. The gRPC `Cancel` message is spec 036.

## Configuration

None.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

Info logs: `task cancelled`, `cancellation requested`, `cancellation signalled` with `task_id` and, for
the first two, `client_id`; the audit entries `cancel` and `cancel_request` are the record. No payload.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 10, 12 | `Canceller` unit tests over every state; HTTP tests of the answers and the scope; integration test through the API with real tokens |
| 02, 13 | dispatcher unit tests of the `cancel` event (removal, job missing, broker down); integration test: a queued and a retrying task are cancelled and their jobs leave Redis |
| 03 | `Attempts.begin` unit test of a cancelled task (exists since 019) and an integration test of a job taken before the removal |
| 04 | `Canceller` unit tests (running: 202 data, stored request, audit, event, repeated request) and integration test |
| 05 | dispatcher test of `Broker.Cancel`; Asynq integration test: the message on `aion:cancel` closes `Delivery.Cancelled` of the worker that runs it and nothing happens to another |
| 06 | runner unit test (signal cancels the handler context) and integration test with `chaos.run` that sleeps: `cancelled`, execution `cancelled` |
| 07, 08 | `Attempts.finish` unit tests with a stored request and each ending; integration tests with `ignore_cancellation` (a result and a timeout) |
| 09 | `Attempts.begin` unit tests (queued and running with a request) and an integration test with a lost worker |
| 11 | integration test with the cancellation and a short handler at the same time: the final state is `cancelled` or `succeeded` and always consistent with the 409 |
| 14 | contract test (Schemathesis) and the scope table test |
| migration | the schema test sees the column |

## Risks and rollback

- A Redis message is not stored: the worker that does not hear it relies on the stored
  request, which only changes how the attempt ends, never its safety.
- Renaming `ClaimEnqueue` touches the dispatcher tests and fakes; their cases stay.
- The new column is read by every query that returns a task; sqlc regenerates them.
- Rollback is reverting the pull request and running the `down` step; requests already stored are lost.
