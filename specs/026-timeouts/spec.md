# 026 — Timeouts per type
Status: Planned
Phase: 3 · Requirements: FR-010, FR-023 · ADRs: ADR-0022

## Context and goal

Every task type already declares a default and a maximum timeout (spec 011), a client can ask for a
timeout up to that maximum (spec 012), and since spec 019 an attempt that runs longer is stopped
and fails as a retryable error. What is missing is that nothing says it was a timeout: the execution
is closed with `retryable_error`, although the data model and the API have the outcome `timeout`
(`docs/SPEC.md`, section 7). This feature records the outcome `timeout`, so that an operator can tell
a slow task from a broken one, and pins down with tests the timeout rules of each task type.

## Scope

In scope:

- A distinct ending for an attempt that exceeded its timeout, and the execution closed with the
  outcome `timeout`; the error text keeps naming the timeout.
- A timed-out attempt is still a retryable failure (FR-023): the task is `retrying` with retries left
  and `dead` otherwise, and it spends a retry.
- A warning log when an attempt times out: task id, attempt number and the timeout.
- Tests of the timeout of each registered type: default, maximum, client override and rejection above
  the maximum.

Out of scope:

- New timeouts or settings: the default and maximum of each type stay as they are
  (`chaos.run` 5 min / 1 h, `email.send` 30 s / 5 min, `report.pdf` 1 min / 10 min).
- Timeouts of things other than an attempt (the whole task, the time in a queue).
- Stopping a handler that ignores cancellation: the worker already gives up waiting for it at the
  timeout (spec 021) and the handler is left to finish by itself.
- Backoff (spec 025), the dead letter queue API (spec 027), cancellation (spec 028).

## User stories

- As an operator, I want an execution that ran out of time to say `timeout`, so that I can tell it
  from a handler that failed.
- As a client, I want every task type to have a known default and maximum timeout, so that a stuck
  task cannot hold a worker for ever.

## Acceptance criteria

- AC-026-01 — Given an attempt that exceeds the timeout of its task, when it ends, then its execution is closed with the outcome `timeout` and an error that names the timeout, and not with `retryable_error`.
- AC-026-02 — Given a timed-out attempt and a task with retries left, then the task is `retrying` with the timeout as `last_error` and the next attempt is delivered later; with no retries left the task is `dead`. Either way a retry is spent.
- AC-026-03 — Given a handler that ignores its cancellation and keeps running past the timeout, then the execution is closed with `timeout` when the timeout comes, and the worker takes other jobs.
- AC-026-04 — Given a handler that fails with an error or a panic before the timeout, or that returns an error just as it is cancelled by a stop of the worker, then the outcome is still `retryable_error` (or `requeued` for a stop), never `timeout`.
- AC-026-05 — Given a timed-out attempt, then the worker logs a warning with the `task_id`, the attempt number and the timeout, and never the payload.
- AC-026-06 — Given the three registered types, when a task is submitted without `timeout_seconds`, then it takes the default of its type: 5 min for `chaos.run` (the configured default), 30 s for `email.send` and 1 min for `report.pdf`.
- AC-026-07 — Given a `timeout_seconds` up to the maximum of the type, then it is kept; above the maximum (1 h, 5 min and 10 min), zero, negative, or not a whole number, then the submission is rejected as invalid input naming `timeout_seconds`.
- AC-026-08 — Given the list of task types, then each shows its default and maximum timeout in seconds.

## Edge cases and errors

- A handler that finishes at the same moment the timeout comes keeps the result if it was ready first
  (already how the runner behaves).
- An error text that does not fit the 4 KiB limit is cut as before.
- An execution that was already closed `retryable_error` before this feature keeps that outcome; no
  data is migrated.
- The Asynq job has 30 s more than the task timeout (ADR-0102), so the worker always decides first.

## Non-functional notes

- No migration: the column already accepts `timeout`.
- No new dependency.
- Logs never carry the payload or the result.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-026-01 | FR-023 | `TestRunnerTimeout`, `TestAC_026_01_02_AttemptsTimeouts`, `TestAC_026_01_02_04_05_ATimeoutIsRecordedAsATimeout` |
| AC-026-02 | FR-023 | `TestAC_026_01_02_AttemptsTimeouts`, `TestAC_026_01_02_04_05_ATimeoutIsRecordedAsATimeout` |
| AC-026-03 | FR-023 | `TestRunnerTimeout`, `TestAC_021_03_08_LongerThanTheTimeout` |
| AC-026-04 | FR-019 | `TestAC_026_04_OnlyTheDeadlineIsATimeout`, `TestAC_026_01_02_04_05_ATimeoutIsRecordedAsATimeout` |
| AC-026-05 | FR-023 | `TestRunnerTimeout`, `TestAC_026_01_02_04_05_ATimeoutIsRecordedAsATimeout` |
| AC-026-06 | FR-010 | `TestAC_026_06_07_TimeoutsOfTheRegisteredTypes` |
| AC-026-07 | FR-010 | `TestAC_026_06_07_TimeoutsOfTheRegisteredTypes` |
| AC-026-08 | FR-010 | `TestAC_011_01_ListTaskTypes` |

## Open questions
- None.
