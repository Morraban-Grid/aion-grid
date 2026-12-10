# 021 — Handler `chaos.run`
Status: In progress
Phase: 2 · Requirements: FR-017, FR-021 · ADRs: ADR-0002, ADR-0087, ADR-0104

## Context and goal

`chaos.run` is the test task: its payload says how it behaves. Its type is declared since spec 011
and its jobs wait in the queue since spec 019. This feature adds its handler, so that for the first
time a task submitted through the API runs to its end, and so that failures can be provoked on
purpose.

## Scope

In scope:

- The handler of `chaos.run` in `aion worker`, with the payload of ADR-0087.
- The permanent error that any handler can return (ADR-0104).

Out of scope:

- Backoff with jitter (spec 025), the outcome `timeout` (spec 026) and cancellation (spec 028).
- Stopping a handler that ignores its context.
- Other handlers (specs 022 and 023).

## User stories

- As an operator, I want a task that sleeps or fails when I ask, so that I can see how the system
  reacts.

## Acceptance criteria

- AC-021-01 — Given `{}`, when the task runs, then it is `succeeded` with the result `{"slept_ms":0,"attempt":1}`.
- AC-021-02 — Given `sleep_ms`, then the handler waits at least that long and reports it in `slept_ms`.
- AC-021-03 — Given a `sleep_ms` longer than the timeout of the task, then the attempt fails as a retryable error that names the timeout.
- AC-021-04 — Given `fail_times` N, then attempts 1 to N fail with a retryable error and attempt N+1 succeeds; with N greater than the retries allow, the task is `dead`.
- AC-021-05 — Given `fail_permanently`, then the task is `failed` after one attempt, the execution is closed with `permanent_error` and the job is not delivered again.
- AC-021-06 — Given a handler of any type that returns a permanent error, then the same happens, whatever retries are left.
- AC-021-07 — Given `panic`, then every attempt fails as a retryable error that says it panicked, and the worker keeps working.
- AC-021-08 — Given `ignore_cancellation` and a `sleep_ms` longer than the timeout, then the handler does not stop when asked, the attempt fails by timeout all the same, and the worker takes other jobs.
- AC-021-09 — Given a task submitted through the API, when the scheduler and the worker run, then it reaches `succeeded` and the API shows its result and its execution.

## Edge cases and errors

- When several options are set they apply in this order: `sleep_ms`, then `panic`, then
  `fail_permanently`, then `fail_times`.
- Without `ignore_cancellation` the sleep ends as soon as the context ends.
- `fail_times` counts the attempts of the task, including those closed as `lost` or `requeued`.
- A payload that does not fit the schema cannot be submitted; if one reaches the handler, it is a
  permanent error.

## Non-functional notes

- The handler is safe to repeat: it has no effect outside its result.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-021-01 | FR-017 | `TestAC_021_ChaosInTheWorker`, `TestAC_021_01_02_ChaosSucceeds` |
| AC-021-02 | FR-017 | `TestAC_021_ChaosInTheWorker`, `TestAC_021_01_02_ChaosSucceeds` |
| AC-021-03 | FR-017 | `TestAC_021_03_08_LongerThanTheTimeout`, `TestAC_021_03_08_ChaosAndItsContext` |
| AC-021-04 | FR-017 | `TestAC_021_ChaosInTheWorker`, `TestAC_021_04_05_07_ChaosFails` |
| AC-021-05 | FR-021 | `TestAC_021_ChaosInTheWorker`, `TestAC_021_04_05_07_ChaosFails`, `TestAttemptsPermanentError` |
| AC-021-06 | FR-021 | `TestAC_021_06_PermanentErrors`, `TestAttemptsPermanentError` |
| AC-021-07 | FR-017 | `TestAC_021_ChaosInTheWorker`, `TestAC_021_04_05_07_ChaosFails` |
| AC-021-08 | FR-017 | `TestAC_021_03_08_LongerThanTheTimeout`, `TestAC_021_03_08_ChaosAndItsContext` |
| AC-021-09 | FR-017 | `TestAC_021_09_SubmittedTaskRunsToItsEnd` |

## Open questions
- None.
