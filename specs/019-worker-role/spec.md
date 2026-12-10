# 019 — `aion worker` role: execution of Go tasks
Status: In progress
Phase: 2 · Requirements: FR-017, FR-019, FR-009, FR-030, FR-033 · ADRs: ADR-0012, ADR-0061, ADR-0099, ADR-0101

## Context and goal

Since spec 018 tasks reach their queue and stay there. This feature makes `aion worker` take the
jobs of the `go.*` queues, run the handler of their type, and record what happened: the state of the
task, one execution per attempt and one audit entry per change. The handlers themselves arrive in
specs 021 to 023; this feature defines what a handler is and everything around it.

## Scope

In scope:

- Taking jobs from the four `go.*` queues with the weights of `AION_QUEUE_WEIGHTS`, running up to
  `AION_WORKER_CONCURRENCY` (10) at the same time.
- What a handler is: it receives the task and its payload and returns a result or an error.
- The middleware around a handler: `running`, execution row, outcome, result, audit entry.
- Success, failure, panic, and an attempt that exceeds its timeout.
- Jobs delivered again after a crash, jobs of finished tasks, and types without a handler.
- A clean stop on SIGTERM that returns unfinished tasks to the queue.

Out of scope:

- Any real handler (specs 021 to 023).
- Backoff with jitter and permanent errors signalled by a handler (spec 025).
- The outcome `timeout` and the rules per type (spec 026), the dead letter queue API (spec 027),
  cancellation (spec 028), worker registry and heartbeats (spec 029).
- Releasing `scheduled` tasks (spec 024): a job of a `scheduled` task waits, like a type without
  a handler.
- Events for the dashboard (spec 034) and metrics (observability specs).

## User stories

- As a client, I want my task to run and to keep its result, so that I can read it later.
- As an operator, I want to see every attempt and to restart workers without losing tasks.

## Acceptance criteria

- AC-019-01 — Given a `queued` task with a handler, when a worker takes its job, then the handler receives the type and payload; while it runs the task is `running` with one more attempt and an open execution with the attempt number, the worker id and the start time.
- AC-019-02 — Given a handler that succeeds, when it returns, then the task is `succeeded` with its result and finish time, the execution is closed with `succeeded`, and the job leaves the broker.
- AC-019-03 — Given a handler that returns an error or panics, and a task with retries left, then the task is `retrying` with the error as `last_error`, the execution is closed with `retryable_error`, the job will be delivered again, and the worker keeps working.
- AC-019-04 — Given a task `retrying`, when its job is delivered again, then it goes to `queued` and `running`, and the attempt has the next number.
- AC-019-05 — Given a failure and no retries left, then the task is `dead`, the execution is closed with `retryable_error`, and the job is not delivered again.
- AC-019-06 — Given an attempt that exceeds the timeout of the task, then the context of the handler is cancelled and it counts as a retryable failure.
- AC-019-07 — Given a result that is not JSON or is over 64 KiB, then the task is `failed`, the execution is closed with `permanent_error`, and the job is not delivered again.
- AC-019-08 — Given any change of state made by the worker, then an audit entry records the old and new state with the actor `worker`.
- AC-019-09 — Given a task left `running` by a worker that died, when its job is delivered again, then the old execution is closed as `lost`, no retry is spent, and the task runs again.
- AC-019-10 — Given a job of a task that is `succeeded`, `failed`, `dead`, `cancelled` or that does not exist, then no handler runs, nothing changes and the job leaves the broker.
- AC-019-11 — Given a job whose type has no handler, or whose task is `scheduled`, then the task does not change, no execution is recorded, no retry is spent, and the job is delivered again later.
- AC-019-12 — Given jobs in several queues and a limit of concurrency, then no more than that many handlers run at once, and every `go.*` queue is served.
- AC-019-13 — Given a SIGTERM while handlers run, then the worker takes no more jobs, waits for them within the grace period, and exits with code 0; a task that did not finish is `queued` again, its execution is `requeued` and no retry is spent.
- AC-019-14 — Given the database fails while the worker saves a change, then nothing is half-saved and the job is delivered again.
- AC-019-15 — Given the role `worker`, then it runs the jobs; the roles `api`, `scheduler` and `gateway` do not, and no worker takes jobs of the `py.*` queues.

## Edge cases and errors

- A job can arrive while the relay is still saving the `queued` state: the worker waits for that
  change and then continues.
- Delivery is at least once: if the result of a finished handler cannot be saved, the handler runs
  again, so handlers must be safe to repeat.
- The stored error text is limited to 4 KiB.
- If Redis is down the worker keeps running, logs a warning and goes on when it is back.
- A job that cannot be read (damaged envelope) is not run and is logged.

## Non-functional notes

- Logs carry `task_id`, `trace_id` and `worker_id`, and never the payload or the result.
- The id of a worker is a new UUIDv7 at each start.
- One execution row per attempt that started (FR-019).

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-019-01 | FR-017, FR-019 | `TestAC_019_01_02_RunsAndStoresTheResult`, `TestRunnerRunsTheHandler`, `TestAttemptsBeginQueued` |
| AC-019-02 | FR-009, FR-019 | `TestAC_019_01_02_RunsAndStoresTheResult`, `TestAttemptsSucceed` |
| AC-019-03 | FR-019 | `TestAC_019_03_04_RetriesAfterErrorsAndPanics`, `TestRunnerFailures`, `TestAttemptsRetryUntilDead` |
| AC-019-04 | FR-019 | `TestAC_019_03_04_RetriesAfterErrorsAndPanics`, `TestAttemptsRetryUntilDead` |
| AC-019-05 | FR-019 | `TestAC_019_05_Dead`, `TestAttemptsRetryUntilDead` |
| AC-019-06 | FR-019 | `TestAC_019_06_Timeout`, `TestRunnerTimeout` |
| AC-019-07 | FR-009 | `TestAC_019_07_InvalidResult`, `TestAttemptsInvalidResult` |
| AC-019-08 | FR-033 | `TestAC_019_01_02_RunsAndStoresTheResult`, `TestAttemptsBeginQueued`, `TestAttemptsSucceed` |
| AC-019-09 | FR-019 | `TestAC_019_09_LeftRunningByADeadWorker`, `TestAttemptsTaskLeftRunning` |
| AC-019-10 | FR-017 | `TestAC_019_10_JobsOfFinishedTasks`, `TestRunnerWithoutRunning`, `TestAttemptsThatDoNotRun` |
| AC-019-11 | FR-017 | `TestAC_019_11_WaitsWithoutSpendingRetries`, `TestRunnerWithoutRunning`, `TestAttemptsThatDoNotRun` |
| AC-019-12 | FR-017 | `TestAC_019_12_ConcurrencyAndQueues` |
| AC-019-13 | FR-030 | `TestAC_019_13_StopFinishesWhatItCan`, `TestRunnerDrainWaits`, `TestRunnerDrainInterrupts`, `TestAttemptsInterrupted` |
| AC-019-14 | FR-019 | `TestAC_019_14_DatabaseFailureLeavesNothingHalfSaved`, `TestRunnerDatabaseFailures`, `TestAttemptsSaveNothingHalfWay` |
| AC-019-15 | FR-017 | `TestAC_019_15_OnlyTheWorkerRunsGoQueues` |

## Open questions
- None.
