# 030 — Graceful shutdown and requeue without retry
Status: Planned
Phase: 3 · Requirements: FR-030, NFR-012 · ADRs: ADR-0112, ADR-0114

## Context and goal

FR-030 asks that a worker that gets SIGTERM stops taking jobs, lets the running ones finish within the grace
period, returns the unfinished ones to the queue without spending a retry, deregisters and exits. Most of it
exists: spec 019 does the stop and the requeue (AC-019-13), spec 028 decides what a stop means for a task
that a client asked to cancel, and spec 029 leaves the worker `draining` and then `stopped`. What is missing
is the proof of the hard cases and the guarantee of NFR-012: the stop ends inside `AION_SHUTDOWN_GRACE`,
and no task is lost. This feature adds those tests and fixes whatever they show. It does not add a new
behaviour on purpose.

## Scope

In scope:

- Tests, and the fixes that they require, for the stop of the `worker` role: a handler that ignores its
  context, the total time of the stop, a job that arrives while the worker drains, a database that fails
  while the interrupted attempts are saved, a task whose cancellation was requested, and the registry.
- An info log for each task that goes back to its queue because of a stop.
- The README.

Out of scope:

- The stop of the roles `api` and `scheduler`.
- Python workers and the gateway (specs 036 and 037), the Kubernetes grace period and `preStop` (Phase 6),
  the chaos test of a rolling update (Phase 7).
- A task that is `running` when its worker dies: Asynq's lease and spec 019 recover it.

## User stories

- As an operator, I want a worker that is stopped to give its unfinished tasks back, so that a rolling update
  loses no task and spends no retry.
- As an operator, I want the stop to end inside the grace period, so that the platform does not have to kill
  the process.

## Acceptance criteria

- AC-030-01 — Given running attempts that finish within the grace period, when the worker gets SIGTERM,
  then it takes no more jobs, waits for them, they are `succeeded`, the process exits with code 0, and its row
  in `workers` is `stopped` with `running_count` 0.
- AC-030-02 — Given an attempt that does not finish within the grace period, then its task is `queued`
  again, its execution is closed as `requeued`, `attempt_count` does not change (also when the task has no
  retries left), and one audit entry `requeue` with the actor `worker` records it.
- AC-030-03 — Given a handler that ignores its context and never returns, then the stop still ends, the task
  is requeued as in AC-030-02, and nothing that the handler does later is saved.
- AC-030-04 — Given any mix of running attempts, then the stop of the process takes no longer than
  `AION_SHUTDOWN_GRACE` (NFR-012), counted from the signal.
- AC-030-05 — Given a job that a draining worker receives, then no attempt starts, the task does not change,
  and the job goes back to its queue at once, where another worker can take it.
- AC-030-06 — Given a task that was requeued by a stop, when another worker takes its job, then it runs as
  attempt 2 with the same retries left, and the first execution stays `requeued`.
- AC-030-07 — Given a database that fails while the interrupted attempts are saved, then the worker still
  exits inside the grace period, nothing is half saved (the task stays `running` with its open execution), the
  error is logged, and the lease of the job brings the task back later (AC-019-09).
- AC-030-08 — Given a running task whose cancellation was requested (spec 028), when the worker stops, then
  the task is `cancelled` and its execution `cancelled`, not requeued.
- AC-030-09 — Given the stop of a worker, then the log says `worker draining`, one line per interrupted task
  with its `task_id` and `attempt` (never its payload), `worker stopped`, and the health endpoint `/readyz`
  answers 503 from the signal on.

## Edge cases and errors

- A second signal ends the process at once (spec 007); the tasks that were not saved come back through the
  lease of Asynq.
- A job that finishes at the moment the grace period ends is saved as finished if it returned first, and
  requeued if the stop got there first; never both (the row of the task is locked by the change).
- A stop that comes before the worker took any job exits at once.

## Non-functional notes

- The budget of the stop is `AION_SHUTDOWN_GRACE`: the handlers get all of it but a reserve for saving the
  interrupted attempts (5 s), the status of the worker (2 s) and the shutdown of Asynq (1 s), or half of the
  grace when it is shorter.
- Logs never carry the payload or the result of a task.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-030-01 | FR-030 | `TestAC_030_01_TheStopWaitsForWhatFinishes`, `TestAC_019_13_StopFinishesWhatItCan` |
| AC-030-02 | FR-030 | `TestAC_030_02_06_UnfinishedTasksGoBackWithoutSpendingARetry`, `TestAttemptsInterrupted` |
| AC-030-03 | FR-030 | `TestAC_030_03_AHandlerThatNeverReturnsDoesNotBlockTheStop`, `TestAC_030_03_04_AHandlerThatNeverReturnsDoesNotHoldTheStop` |
| AC-030-04 | NFR-012 | `TestAC_030_04_TheHandlersAndTheReserveFitTheGrace`, `TestAC_030_03_04_AHandlerThatNeverReturnsDoesNotHoldTheStop` |
| AC-030-05 | FR-030 | `TestRunnerDrainWaits`, `TestAC_030_05_ADrainingWorkerTakesNoMoreJobs` |
| AC-030-06 | FR-030 | `TestAC_030_02_06_UnfinishedTasksGoBackWithoutSpendingARetry` |
| AC-030-07 | FR-030 | `TestAC_030_07_ADatabaseThatFailsDoesNotHoldTheStop` |
| AC-030-08 | FR-030 | `TestAC_030_08_ACancelledTaskIsNotRequeuedByAStop`, `TestAC_028_06_08_AttemptsOfACancelledTask` |
| AC-030-09 | FR-030 | `TestAC_030_09_TheInterruptedAttemptIsLogged`, `TestAC_030_09_TheStopIsLoggedAndTheWorkerIsNotReady` |

## Open questions
- None.
