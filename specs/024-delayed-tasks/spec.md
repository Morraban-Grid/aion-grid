# 024 — Delayed tasks
Status: In progress
Phase: 2 · Requirements: FR-001, FR-012 · ADRs: ADR-0107

## Context and goal

A task submitted with `process_at` in the future is `scheduled` and sits in the broker until that
time (specs 012 and 018). When the time comes it must become `queued` and run. Today nothing does
that: the worker leaves a `scheduled` task waiting. This feature closes the gap, in the scheduler and
in the worker (ADR-0107).

## Scope

In scope:

- The scheduler moves the `scheduled` tasks whose time has come to `queued`.
- The worker releases and runs a `scheduled` task whose time has come.
- A `scheduled` task whose time has not come keeps waiting.

Out of scope:

- Cancelling a scheduled task (FR-025) and recurring tasks (cron).
- A new setting: the scheduler uses `AION_OUTBOX_POLL` and `AION_OUTBOX_BATCH`.

## User stories

- As a client, I want a task with `process_at` to run at that time and not before.
- As an operator, I want a delayed task to run even if the scheduler is stopped.

## Acceptance criteria

- AC-024-01 — Given the scheduler is running and a `scheduled` task whose `process_at` has come, then it becomes `queued` within a few polls, with an audit entry `release` (`scheduled` to `queued`, actor `scheduler`), and nothing is published to the broker again.
- AC-024-02 — Given a `scheduled` task whose `process_at` has not come, then the scheduler leaves it as it is.
- AC-024-03 — Given no scheduler is running and the broker hands a `scheduled` task whose time has come to a worker, then the worker releases it and runs it, and the task ends `succeeded` with audit entries for the release (actor `worker`) and for the start.
- AC-024-04 — Given the broker hands a worker a `scheduled` task whose time has not come, then the worker leaves it waiting without spending a retry.
- AC-024-05 — Given several schedulers and workers act on the same due tasks, then each task is released once, and a task that was cancelled or finished meanwhile is not released.
- AC-024-06 — Given a task submitted through the API with `process_at` a few seconds ahead, when a scheduler and a worker run, then it is `scheduled` at first, does not run before `process_at`, and then it is `queued` and `succeeded`.
- AC-024-07 — Given the database cannot be reached, then the scheduler logs it, waits and tries again, and it releases the due tasks when the database is back.

## Edge cases and errors

- A scheduler that stops while it releases saves nothing of the batch it was making.
- At most `AION_OUTBOX_BATCH` tasks are released per poll; the rest go in the next one.
- The logs name the task, never the payload.

## Non-functional notes

- The check only reads the tasks that are `scheduled` and due, so it stays cheap with many tasks.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-024-01 | FR-012 | `TestReleaserQueuesTheDueTasks`, `TestScheduledTasksHaveAPartialIndex`, `TestAC_024_01_02_SchedulerReleasesTheDueTasks` |
| AC-024-02 | FR-012 | `TestReleaserLeavesTheTasksThatAreNotDue`, `TestAC_024_01_02_SchedulerReleasesTheDueTasks` |
| AC-024-03 | FR-012 | `TestAttemptsReleaseADueScheduledTask`, `TestAC_024_03_04_WorkerReleasesWithoutTheScheduler` |
| AC-024-04 | FR-012 | `TestAttemptsWaitForAScheduledTaskThatIsNotDue`, `TestAC_024_03_04_WorkerReleasesWithoutTheScheduler` |
| AC-024-05 | FR-012 | `TestReleaserSkipsOtherStates`, `TestReleaserSavesNothingHalfWay`, `TestAC_024_05_EachTaskIsReleasedOnce` |
| AC-024-06 | FR-001, FR-012 | `TestAC_024_06_ADelayedTaskRunsAtItsTime` |
| AC-024-07 | FR-012 | `TestRelayNamesItsLoopInTheLogs`, `TestReleaserSavesNothingHalfWay` |

## Open questions
- None.
