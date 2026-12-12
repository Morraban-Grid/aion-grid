# 025 — Retries with exponential backoff and jitter
Status: In progress
Phase: 3 · Requirements: FR-019, FR-020, FR-021 · ADRs: ADR-0018, ADR-0108

## Context and goal

Since spec 019 a task that fails with a retryable error goes to `retrying` and its job is delivered
again, and a handler can signal a permanent error with `execution.Permanent`. But the wait between
two attempts is the default delay of Asynq, and the settings `AION_RETRY_BASE` and
`AION_RETRY_CAP` are read and then ignored. This feature makes the wait follow FR-020: exponential
backoff with full jitter, from those two settings, so that many failing tasks do not retry all at
the same moment. It also pins down, with tests, the rules about permanent errors and the number of
retries (FR-021), which until now were only covered through other features.

## Scope

In scope:

- The backoff function: for retry number `n` (the first retry is number 1) the ceiling is
  `min(cap, base × 2^(n-1))` and the wait is a random duration between 0 and that ceiling
  (full jitter).
- Using it for every job that is delivered again after a retryable failure (an error, a panic or
  a timeout).
- Reading `AION_RETRY_BASE` (2 s) and `AION_RETRY_CAP` (10 min) in the worker.
- The log line of a retry: task id, attempt number and the wait chosen.
- Tests of the permanent-error and `max_retries` rules (FR-021): no retry after a permanent error;
  `max_retries = 0` means one attempt only; `max_retries = n` means at most `n + 1` attempts.

Out of scope:

- Timeouts per type (spec 026), the dead letter queue API (spec 027), cancellation of a task that
  waits for its retry (spec 028).
- A field with the time of the next retry in the API (not in the data model of `docs/SPEC.md`).
- Per-type or per-task backoff settings: base and cap are global.
- The waits of jobs that do not spend a retry (a task that is not due, a type without handler,
  a requeue after a shutdown): they keep their own delays.

## User stories

- As an operator, I want failed tasks to retry after a growing and random wait, so that a broken
  dependency is not hit by all of them at once when it comes back.
- As a client, I want a task that can never succeed to fail at once, so that I do not wait for
  retries that cannot help.

## Acceptance criteria

- AC-025-01 — Given a base `b` and a cap `c`, when the wait for retry `n` is computed with a random fraction `f` in `[0, 1)`, then it is `f × min(c, b × 2^(n-1))`; so it is never negative, never above the cap, and its ceiling doubles with each retry until it reaches the cap.
- AC-025-02 — Given any number of retries, even a very large one, when the wait is computed, then it does not overflow: it is at most the cap.
- AC-025-03 — Given a base or a cap that is zero or negative, then the wait is zero.
- AC-025-04 — Given a worker with `AION_RETRY_BASE` and `AION_RETRY_CAP`, when a task fails with a retryable error, a panic or a timeout and has retries left, then its job is delivered again after the wait of the backoff for that retry, and the task is `retrying` until then.
- AC-025-05 — Given the same failing task, when its successive retries are observed, then the waits stay inside the ceilings of the first, second, third… retry and are not all equal.
- AC-025-06 — Given a handler that signals `Permanent`, when it fails, then the task is `failed` at once, the execution is closed with `permanent_error`, the job is not delivered again and no retry is spent, even when retries are left.
- AC-025-07 — Given a task with `max_retries = 0`, when its only attempt fails with a retryable error, then the task is `dead` with no second attempt.
- AC-025-08 — Given a task with `max_retries = n` that always fails with a retryable error, then it runs exactly `n + 1` attempts and ends `dead`, one execution per attempt.
- AC-025-09 — Given a retry that is scheduled, then the log line of the worker carries the `task_id`, the attempt number and the wait chosen, and never the payload.
- AC-025-10 — Given a job that does not spend a retry (not due, no handler, requeue), then it keeps its own delay and the backoff does not apply.

## Edge cases and errors

- The jitter is full: a wait can be close to zero. That is the intended behaviour of FR-020.
- `AION_RETRY_CAP` below `AION_RETRY_BASE` is already rejected at start (spec 004).
- A base above the cap of the first retry is cut to the cap.
- Asynq keeps the time of a retry in whole seconds, so a delivery can come up to one second before the wait chosen.
- The delay is set when the attempt fails, so a restart of the worker does not lose it: Asynq keeps
  the job in Redis with its time.

## Non-functional notes

- The random source is injected, so tests do not depend on chance.
- No new dependency.
- Logs never carry the payload or the result.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-025-01 | FR-020 | `TestAC_025_01_BackoffDoublesUpToTheCap`, `TestBackoffClampsTheFraction` |
| AC-025-02 | FR-020 | `TestAC_025_02_BackoffDoesNotOverflow` |
| AC-025-03 | FR-020 | `TestAC_025_03_BackoffWithoutBaseOrCap` |
| AC-025-04 | FR-020 | `TestAC_025_04_RetriesWaitForTheBackoff`, `TestAC_025_04_TheWorkerRetriesWithTheConfiguredBackoff` |
| AC-025-05 | FR-020 | `TestBackoffWaitsAreSpreadInsideTheirCeiling`, `TestAC_025_04_RetriesWaitForTheBackoff` |
| AC-025-06 | FR-021 | `TestAC_025_06_APermanentErrorIsNotRetried` |
| AC-025-07 | FR-019 | `TestAC_025_07_08_TheNumberOfAttemptsIsMaxRetriesPlusOne` |
| AC-025-08 | FR-019 | `TestAC_025_07_08_TheNumberOfAttemptsIsMaxRetriesPlusOne` |
| AC-025-09 | FR-020 | `TestAC_025_04_RetriesWaitForTheBackoff`, `TestAC_025_04_TheWorkerRetriesWithTheConfiguredBackoff` |
| AC-025-10 | FR-017 | `TestAC_025_10_OtherDelaysKeepTheirOwn` |

## Open questions
- None.
