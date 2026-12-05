# 010 — Task domain
Status: In progress
Phase: 1 · Requirements: FR-001, FR-009, FR-020…FR-027, FR-033, NFR-010 · ADRs: ADR-0019, ADR-0058, ADR-0084, ADR-0085

## Context and goal

A task is the central object of Aion-Grid. This feature defines what a task is and which changes of
state are allowed, in one place, so that the following specs cannot move a task in any other way.

## Scope

In scope:

- The task entity and its data (§6.1), the 4 priorities and the 9 states.
- Every transition of the state machine (§6.2), plus discarding (ADR-0084).
- Counting the attempts that use up retries.
- Domain errors, using the kinds of the shared kernel.
- Updating the state diagram in `docs/`.

Out of scope:

- Task types, their JSON Schemas, defaults and maximum timeout (spec 011).
- Saving tasks, outbox, audit entries and idempotency (spec 012).
- HTTP endpoints; nothing changes for a user of `aion` yet.
- Execution records, backoff delays and timers (specs 019, 025, 026).
- Asking a running worker to stop (spec 028).
- Database changes.

## User stories

- As a developer of later features, I want the task rules in one place, so that no feature can
  leave a task in an impossible state.
- As an operator, I want every change of state to be known, so that it can be audited.

## Acceptance criteria

- AC-010-01 — Given valid data, when a task is created, then it is `pending` with no attempts, and its identifier and creation time come from the `IDGenerator` and `Clock`.
- AC-010-02 — Given a missing type or client, an unknown priority, a timeout that is not a positive number of whole seconds, negative maximum retries or a payload that is not valid JSON, when a task is created, then it is rejected as invalid input naming every wrong field.
- AC-010-03 — Given a `pending` task, when it is published, then it is `scheduled` if `process_at` is in the future and `queued` otherwise; a `scheduled` task becomes `queued` only once `process_at` is reached.
- AC-010-04 — Given a `queued` task, when it starts, then it is `running` and `attempt_count` grows by 1.
- AC-010-05 — Given a `running` task, when it succeeds, then it is `succeeded` with its optional result and result references; a result that is not valid JSON or is over 64 KiB, or an empty reference, is rejected.
- AC-010-06 — Given a `running` task, when it fails with a retryable error (a timeout is one), then it is `retrying` if retries are left and `dead` otherwise, keeping the error; a `retrying` task can return to `queued`. With `max_retries` = N there are at most N + 1 attempts.
- AC-010-07 — Given a `running` task, when it fails with a permanent error, then it is `failed`, keeping the error.
- AC-010-08 — Given a `running` task, when it is requeued (shutdown or lost worker), then it is `queued` and that attempt does not use up a retry.
- AC-010-09 — Given a task in `pending`, `scheduled`, `queued` or `retrying`, when it is cancelled, then it is `cancelled`; a `running` task becomes `cancelled` only when its worker confirms it stopped.
- AC-010-10 — Given a `failed` or `dead` task, when it is retried from the DLQ, then it is `queued`, `attempt_count` is 0 and it is no longer finished.
- AC-010-11 — Given a `failed` or `dead` task, when it is discarded, then it is `cancelled`.
- AC-010-12 — Given any state, when an operation that has no transition from it is applied, then it is rejected as a conflict and the task does not change.
- AC-010-13 — Given any accepted transition, when it happens, then the previous state, new state and time are reported, and the task's update time changes.

## Edge cases and errors

- A rejected operation changes nothing, including times and counters.
- A task is finished in `succeeded`, `failed`, `dead` and `cancelled`: its finish time is set on
  entering them. Discarding sets it again, so the 30 days of retention count from the discard.
- A client cancelling a `succeeded`, `failed`, `dead` or `cancelled` task gets a conflict (FR-027).
- `max_retries` = 0 means that the first retryable error leads to `dead`.
- `attempt_count` counts only the attempts that use up retries.

## Non-functional notes

- The domain uses only the standard library and the shared kernel (checked in CI).
- Coverage of `domain` stays at 80% or more; every pair of state and operation is tested.
- Error messages never include the payload or the result.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-010-01 | FR-001, FR-005 | `TestAC_010_01_NewTask` |
| AC-010-02 | FR-001 | `TestAC_010_02_InvalidTask` |
| AC-010-03 | FR-012 | `TestAC_010_03_PublishAndRelease` |
| AC-010-04 | FR-019 | `TestAC_010_04_Start` |
| AC-010-05 | FR-009 | `TestAC_010_05_Succeed` |
| AC-010-06 | FR-020, FR-022, FR-023 | `TestAC_010_06_RetryableFailure` |
| AC-010-07 | FR-021 | `TestAC_010_07_PermanentFailure` |
| AC-010-08 | FR-030 | `TestAC_010_08_Requeue` |
| AC-010-09 | FR-025, FR-026 | `TestAC_010_09_Cancel` |
| AC-010-10 | FR-024, ADR-0085 | `TestAC_010_10_RetryFromDLQ` |
| AC-010-11 | FR-024, ADR-0084 | `TestAC_010_11_Discard` |
| AC-010-12 | FR-027, §6.2 | `TestAC_010_12_EveryStateAndOperation` |
| AC-010-13 | FR-033 | `TestAC_010_13_TransitionReport` |

## Open questions

None.
