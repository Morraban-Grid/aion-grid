# 028 — Cancellation of tasks
Status: Planned
Phase: 3 · Requirements: FR-025, FR-026, FR-027, FR-034 · ADRs: ADR-0020, ADR-0111, ADR-0112

## Context and goal

A client can submit a task but cannot take it back. This feature adds `POST /api/v1/tasks/{id}/cancel`.
A task that waits (`pending`, `scheduled`, `queued`, `retrying`) is cancelled at once and its job leaves
the queue. A task that runs gets a cooperative request: the worker cancels the context of the handler
and, when it stops, the task is `cancelled` (FR-026). The state machine already has `Cancel` and
`ConfirmCancellation` (spec 010); what is missing is the endpoint, the signal to the worker and the
rules for a handler that does not obey.

## Scope

In scope:

- `POST /api/v1/tasks/{id}/cancel` with the scope `tasks:write` and the answers of ADR-0111.
- The cancellation of waiting tasks, and the removal of their jobs from the broker through the
  outbox (event kind `cancel`).
- The request for a running task: stored in the task (`cancel_requested_at`, one migration), sent to
  the worker, and the rules of ADR-0112 for how the attempt ends.
- The outcome `cancelled` of an execution, an audit entry for the request and another when the task is
  cancelled.
- `api/openapi.yaml`, the README and the traceability.

Out of scope:

- Cancelling tasks of the dead letter queue (discarding does that, spec 027).
- Python workers receiving the signal (spec 036 adds `Cancel` to the gRPC stream).
- Cancelling many tasks at once.
- Showing `cancel_requested_at` in the task of the API.
- Events for the dashboard (spec 034).

## User stories

- As a client, I want to cancel a task that I no longer need, so that it does not run.
- As a client, I want to stop a task that is running, so that it does not use the worker any longer.

## Acceptance criteria

- AC-028-01 — Given a task in `pending`, `scheduled`, `queued` or `retrying`, when it is cancelled, then the answer is 200 with the task as `GET /tasks/{id}` shows it, its status is `cancelled` with a finish time, and an audit entry `cancel` records the old and new state and the client as actor.
- AC-028-02 — Given a task cancelled while it waits, then an outbox event `cancel` is saved in the same transaction, and the relay removes its job from the queue; if the job is not there any more, nothing fails.
- AC-028-03 — Given a job that a worker takes before the removal, or a job that stays in the broker, when the worker begins it, then nothing runs, nothing changes and the job leaves the broker (spec 019).
- AC-028-04 — Given a `running` task, when it is cancelled, then the answer is 202 with the task still `running`, `cancel_requested_at` is set, an audit entry `cancel_request` and an outbox event `cancel` are saved in the same transaction, and a repeated request answers 202 again without a new audit entry.
- AC-028-05 — Given the event of a running task, when the relay takes it, then the worker that runs the task cancels the context of its handler; a worker that does not run it ignores the signal.
- AC-028-06 — Given a handler that stops when its context is cancelled, then the task becomes `cancelled` (audit `cancel`, actor `worker`), its execution is closed with the outcome `cancelled`, no retry is spent and its job leaves the broker.
- AC-028-07 — Given a handler that ignores the cancellation and returns a result, then the task is `succeeded` and the execution `succeeded`.
- AC-028-08 — Given a handler that ignores the cancellation and then fails, panics or runs out of time, or a worker that stops while the task runs, then the task is `cancelled`, the execution is closed with the outcome `cancelled`, and no retry is spent.
- AC-028-09 — Given a task with a stored request whose job is delivered again before it ran (its worker was lost or requeued it), then the task is `cancelled`, no handler runs, and the old open execution, if any, is closed as `lost`.
- AC-028-10 — Given a task in `succeeded`, `failed`, `dead` or `cancelled`, when it is cancelled, then the answer is 409 and nothing changes; an identifier that is not a task, or not valid, answers 404.
- AC-028-11 — Given a cancellation and the end of the attempt at the same moment, then the task row decides: either the cancellation arrives first and rule AC-028-06 to 08 apply, or the task already ended and the answer is 409.
- AC-028-12 — Given a call without a token, with a token without `tasks:write` or with one that is not valid, then the answer is 401 or 403 and nothing changes.
- AC-028-13 — Given the database is unreachable, then the answer is a 500 problem without internal details; given the broker is unreachable, the cancellation is still saved and the relay removes the job when the broker is back.
- AC-028-14 — Given the contract tests, then the endpoint against a real database matches `api/openapi.yaml`, and the scope table matches the contract.

## Edge cases and errors

- A task that is `pending` has an `enqueue` event that is not published yet: the dispatcher drops it
  because the task is `cancelled` (spec 018).
- A cancelled task cannot be retried, discarded or cancelled again; the list of the DLQ does not show it.
- If the worker stops the handler and saving the end fails, the job is delivered again, and the
  stored request makes the task `cancelled` (AC-028-09).
- The signal can be lost; the stored request is what makes the cancellation certain.
- A `retrying` task has its job waiting in the broker for its backoff; removing it is the same as for
  a queued one.

## Non-functional notes

- The cancellation uses `tasks:write`, the rate limit of spec 015 and the audit log (FR-034).
- Logs carry `task_id` and the client, never the payload.
- One migration: `cancel_requested_at timestamptz` on `tasks`, with its `down` step.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-028-01 | FR-025 | `TestAC_028_01_02_CancelATaskThatWaits` (unit, integration), `TestAC_028_04_RequestCancellation` |
| AC-028-02 | FR-025 | `TestAC_028_01_02_CancelATaskThatWaits` (integration), `TestAC_028_02_DispatchRemovesTheJobOfACancelledTask`, `TestDispatchIgnoresAJobThatIsRunning`, `TestDispatchHasNothingToDoForATaskThatEnded` |
| AC-028-03 | FR-025 | `TestAC_028_03_ACancelledTaskDoesNotRun`, `TestAC_028_03_AJobTakenBeforeTheRemovalDoesNothing` |
| AC-028-04 | FR-026 | `TestAC_028_04_RequestCancellation`, `TestAC_028_04_CancelARunningTaskStoresTheRequest`, `TestAC_028_04_05_06_CancelARunningTask`, `TestTasksStoreTheCancellationRequest`, `TestAC_008_03_DownStatusUp` |
| AC-028-05 | FR-026 | `TestAC_028_05_DispatchAsksTheWorkerToCancel`, `TestAC_028_05_06_TheSignalCancelsTheHandler`, `TestASignalAfterTheEndChangesNothing`, `TestAC_028_05_TheBrokerCancelsTheJobThatRuns` |
| AC-028-06 | FR-026 | `TestAC_028_05_06_TheSignalCancelsTheHandler`, `TestAC_028_06_08_AttemptsOfACancelledTask`, `TestAC_028_04_05_06_CancelARunningTask` |
| AC-028-07 | FR-026 | `TestAC_028_07_AResultWinsOverACancellation`, `TestAC_028_07_AResultWinsOverTheCancellation` |
| AC-028-08 | FR-026 | `TestAC_028_06_08_AttemptsOfACancelledTask`, `TestAC_028_08_AHandlerThatDoesNotStopEndsCancelled` |
| AC-028-09 | FR-026 | `TestAC_028_09_ACancelledTaskIsNotRunAgain`, `TestAC_028_09_ALostWorkerDoesNotRunACancelledTask` |
| AC-028-10 | FR-027 | `TestAC_028_10_CancelWhatEndedOrDoesNotExist` (unit, integration) |
| AC-028-11 | FR-027 | `TestAC_028_11_TheTaskRowDecidesTheRace` |
| AC-028-12 | FR-025 | `TestAC_028_12_13_TheScopeAndTheDatabase` |
| AC-028-13 | FR-025 | `TestAC_028_13_ACancellationIsAllOrNothing`, `TestAC_028_13_DispatchWaitsForTheBrokerToCancel`, `TestAC_028_12_13_TheScopeAndTheDatabase` |
| AC-028-14 | FR-025 | `TestScopesOfTheRoutes` (AC-014-10), the contract test (Schemathesis) of `make test-integration` |

## Open questions
- None.
