# 027 — Dead Letter Queue API
Status: Done
Phase: 3 · Requirements: FR-022, FR-024, FR-034 · ADRs: ADR-0019, ADR-0084, ADR-0085, ADR-0109, ADR-0110

## Context and goal

A task that fails for good ends `failed` (permanent error) or `dead` (no retries left). Since spec 010
the state machine can retry or discard such a task, but nothing exposes it. This feature adds the
endpoints of the DLQ: list the tasks in `failed` and `dead`, retry them and discard them, one by one
or in bulk. A retry gives the task all its retries again and puts it back in its queue (ADR-0085);
a discard cancels it (ADR-0084). Both are audited.

## Scope

In scope:

- `GET /api/v1/dlq`: the tasks in `failed` or `dead`, with filters and cursor pagination.
- `POST /api/v1/dlq/retry` and `POST /api/v1/dlq/discard` with `{ids}` or `{filter}` (ADR-0110).
- The new scopes `dlq:read` and `dlq:write` (ADR-0109).
- Publishing a retried task: its state is `queued`, `attempt_count` is 0, and the broker receives its
  job through the outbox, as for any task.
- An audit entry per task changed, with the actor that called.
- `api/openapi.yaml`, the table of scopes and the README.

Out of scope:

- Users, roles and the dashboard screen of the DLQ (phase 5).
- Changing the payload or the settings of a task when retrying it.
- Bulk actions of more than 500 tasks in one call (repeat the call).
- The audit log API (spec 032), cancellation by clients (spec 028), real-time events (spec 034).

## User stories

- As an operator, I want to see the tasks that failed for good and why, so that I can decide what to
  do with them.
- As an operator, I want to retry many of them once the cause is fixed, so that I do not have to
  submit them again.
- As an operator, I want to discard the ones that are not worth retrying, so that the DLQ only has
  tasks that need a decision.

## Acceptance criteria

- AC-027-01 — Given tasks in several states, when `GET /dlq` is called, then only `failed` and `dead` tasks are listed, newest first, at most 50, in the list-item form of ADR-0094 (with `last_error`, without payload or result), and each page follows the rules of spec 013 (cursor, `limit` from 1 to 200, last page with a null `next_cursor`).
- AC-027-02 — Given the filters `status` (`failed` or `dead`), `type`, `created_from` and `created_to`, when they are used alone or together, then only the tasks that fit all of them are listed; an unknown status (including a status that is not in the DLQ), a time that is not RFC 3339 or a wrong `limit` or cursor answers 422 naming each wrong field.
- AC-027-03 — Given a `failed` or `dead` task, when it is retried by its identifier, then it is `queued` with `attempt_count` 0 and its error kept, an outbox event is stored in the same transaction, and the relay publishes its job to the queue of its type and priority; the identifier is in `done`.
- AC-027-04 — Given a retried task and a worker, then the task runs again with its attempt count starting from 1 and all its retries, and its previous executions stay in its history; the new executions continue their numbering.
- AC-027-05 — Given a `failed` or `dead` task, when it is discarded, then it is `cancelled`, nothing is published, and the identifier is in `done`.
- AC-027-06 — Given a body with `filter`, when it is retried or discarded, then up to 500 matching tasks are changed, oldest first, and the answer gives how many still match in `remaining`; repeating the call until `remaining` is 0 changes every matching task once. `{filter: {}}` means the whole DLQ.
- AC-027-07 — Given a body with `ids`, when some tasks are not in the DLQ (they are `succeeded`, `queued`, `cancelled`…), or do not exist, or the identifier is malformed, then the others are changed, the answer is 200, and each of those is in `skipped` with the reason `not_in_dlq` or `not_found`; a repeated call changes nothing.
- AC-027-08 — Given a body with both `ids` and `filter`, with neither, with an empty or longer than 500 `ids`, with an empty or `null` identifier, or with an invalid filter, then the answer is 422 naming each wrong field and nothing changes.
- AC-027-09 — Given two admins that retry or discard the same task at the same moment, then only one changes it and the other gets it in `skipped` with `not_in_dlq`.
- AC-027-10 — Given a retry or a discard, then an audit entry is saved for each task changed, in the same transaction, with the action `dlq_retry` or `dlq_discard`, the old and new state and the client that called as actor; a task that is skipped has no entry.
- AC-027-11 — Given a client without `dlq:read` or without `dlq:write` (for example one with `tasks:write` only), when it calls the endpoints, then the answer is 403 and nothing changes; a call without a valid token is 401.
- AC-027-12 — Given the database is unreachable, then the answer is a 500 problem without internal details; a task whose change fails is not half saved.
- AC-027-13 — Given the contract tests, then the three endpoints against a real database match `api/openapi.yaml`, and the table of scopes matches the contract.

## Edge cases and errors

- A body that is not JSON, or has fields of the wrong type, is unreadable and answers 400 (`bad_request`),
  as everywhere in the API; 422 is for a readable body whose selection is not valid.
- A task retried from `dead` that fails again goes through the retries as a new task would, and can
  return to the DLQ.
- If the broker is down, the retry is still saved: the outbox event waits and the relay publishes it
  when the broker is back (ADR-0011).
- A `failed` or `dead` task whose type is no longer registered is retried and stays `queued` until a
  worker knows the type (spec 019).
- Retrying does not change `process_at`; a time already past does not delay the job.
- An identifier in `ids` that appears twice is changed once and reported once.
- The limit of 500 applies to the number of tasks changed, not to the size of the answer, which is at
  most 500 identifiers plus the skipped ones.

## Non-functional notes

- A bulk call does one short transaction per task, so a slow or failing task does not block the rest.
- Logs carry the number of tasks changed and skipped, and never the payload.
- The endpoints are subject to the rate limit of spec 015.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-027-01 | FR-022 | `TestAC_027_01_02_ListTheDLQ` (unit and integration) |
| AC-027-02 | FR-022 | `TestAC_027_01_02_ListTheDLQ` (unit and integration) |
| AC-027-03 | FR-024 | `TestAC_027_03_RetryPutsTheTasksBackInTheirQueues`, `TestAC_027_03_DispatchPublishesATaskRetriedFromTheDLQ`, `TestAC_027_03_04_RetryRunsTheTaskAgain` |
| AC-027-04 | FR-024 | `TestAC_027_03_04_RetryRunsTheTaskAgain` |
| AC-027-05 | FR-024 | `TestAC_027_05_DiscardCancelsTheTasks`, `TestAC_027_05_DiscardCancelsTheTask` |
| AC-027-06 | FR-024 | `TestAC_027_06_AFilterChangesAtMost500Tasks` (unit and integration), `TestAFilterChoosesTheTasks` |
| AC-027-07 | FR-024 | `TestAC_027_07_WhatIsNotInTheDLQIsSkipped` (unit and integration) |
| AC-027-08 | FR-024 | `TestAC_027_08_InvalidSelectionsChangeNothing`, `TestAC_027_08_InvalidSelectionsAnswer422` |
| AC-027-09 | FR-024 | `TestAC_027_09_TwoAdminsAtOnceChangeEachTaskOnce` |
| AC-027-10 | FR-034 | `TestAC_027_03_RetryPutsTheTasksBackInTheirQueues`, `TestAC_027_05_DiscardCancelsTheTasks`, `TestAC_027_07_WhatIsNotInTheDLQIsSkipped`, `TestAC_027_03_04_RetryRunsTheTaskAgain` |
| AC-027-11 | FR-024 | `TestAC_027_11_TheScopesProtectTheDLQ` |
| AC-027-12 | FR-024 | `TestAC_027_12_AFailureLeavesNothingHalfSaved`, `TestAC_027_12_DatabaseDown` |
| AC-027-13 | FR-024 | `TestAC_011_09_Contract`, the scope table test of spec 014 |

## Open questions
- None.
