# 012 — Submit task
Status: In progress
Phase: 1 · Requirements: FR-001…FR-005, FR-033, NFR-006, NFR-007 · ADRs: ADR-0011, ADR-0080, ADR-0089, ADR-0090, ADR-0091, ADR-0092

## Context and goal

A client submits work through the API. The task must be saved safely: nothing is lost, nothing is
half saved, and sending the same request twice does not create it twice.

## Scope

In scope:

- `POST /api/v1/tasks` with `type`, `payload` and the optional `priority`, `process_at`,
  `timeout_seconds`, `max_retries` and `Idempotency-Key`.
- Saving the task, its outbox event and its audit entry in one transaction.
- Idempotency keys that protect for 24 hours (`AION_IDEMPOTENCY_TTL`).
- The payload size limit (`AION_MAX_PAYLOAD`).

Out of scope:

- Publishing outbox events and running tasks (Phase 2). A submitted task stays `pending`.
- Reading tasks (spec 013).
- Authentication (spec 014, ADR-0089) and rate limiting (spec 015).
- Trace identifiers and metrics (Phase 6).
- Reading the audit log and retention (spec 032).

## User stories

- As a client developer, I want to submit a task and get its identifier, so that I can follow it.
- As a client developer, I want to retry a request safely, so that a network error does not create
  the task twice.

## Acceptance criteria

- AC-012-01 — Given a valid request, when it is submitted, then the answer is 202 with `id` and `status` `pending`, and the stored task has the values of the request, the defaults of its type for the rest and the client `anonymous`.
- AC-012-02 — Given a submission, when it is saved, then the task, one `enqueue` outbox event and one audit entry are stored together; if any of them cannot be stored, none is.
- AC-012-03 — Given an unknown type, a payload that does not fit its schema or an option the type does not allow, when it is submitted, then the answer is 422 naming every wrong field, nothing is stored and the key stays unused.
- AC-012-04 — Given a body that is not a JSON object or not sent as JSON, when it is submitted, then the answer is 400; given an unknown field or a field with the wrong kind of value, then it is 422 naming the field; nothing is stored.
- AC-012-05 — Given a payload or body over the limit, when it is submitted, then the answer is 413 and nothing is stored.
- AC-012-06 — Given a key used less than 24 hours ago with the same data, when it is submitted again, then the answer is 200 with the original task and nothing new is stored.
- AC-012-07 — Given a key used less than 24 hours ago with different data, when it is submitted, then the answer is 409.
- AC-012-08 — Given a key used more than 24 hours ago, when it is submitted, then a new task is created and the key now refers to it.
- AC-012-09 — Given several requests with the same new key at the same time, when they are processed, then exactly one task is created and the others get it (or 409 if their data differs).
- AC-012-10 — Given an `Idempotency-Key` that is empty, too long or has other characters, when it is submitted, then the answer is 422 naming `Idempotency-Key`.
- AC-012-11 — Given the database is unreachable, when a task is submitted, then the answer is a 500 problem without internal details.
- AC-012-12 — Given the contract tests, when they run, then submission against a real database matches `api/openapi.yaml`.

## Edge cases and errors

- A `process_at` in the past means "as soon as possible"; it is stored as sent, in UTC.
- A payload the database cannot store (a NUL character in a string) is rejected as invalid input.
- Different clients can use the same key (from spec 014 on).
- Error messages and logs never include the payload or the key.

## Non-functional notes

- Security: no token until spec 014 (ADR-0089).
- Consistency: nothing reaches the broker without a committed row, because this feature only
  writes to the database (NFR-006).
- Performance: one transaction per submission; NFR-001 is measured in Phase 7.
- Observability: one log line per created task, with `task_id`.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-012-01 | FR-001, FR-005 | `TestAC_012_01_Submit`, `TestSubmitStoresEverything`, `TestSubmitAccepted` |
| AC-012-02 | FR-005, FR-033 | `TestAC_012_02_AllOrNothing`, `TestSubmitFailureStoresNothing`, `TestRecord` |
| AC-012-03 | FR-002, FR-003 | `TestAC_012_03_Invalid`, `TestSubmissionKeys` |
| AC-012-04 | FR-001 | `TestAC_012_04_UnreadableBody` |
| AC-012-05 | §12 | `TestAC_012_05_TooLarge` |
| AC-012-06 | FR-004 | `TestAC_012_06_Replay`, `TestSubmitSameData`, `TestSubmissionKeys` |
| AC-012-07 | FR-004 | `TestAC_012_07_DifferentData`, `TestSubmissionKeys` |
| AC-012-08 | FR-004, ADR-0080 | `TestAC_012_08_ExpiredKey`, `TestSubmissionKeys` |
| AC-012-09 | FR-004 | `TestAC_012_09_Concurrent`, `TestSubmitLosingTheRace` |
| AC-012-10 | FR-004 | `TestAC_012_10_BadKey` |
| AC-012-11 | NFR-007 | `TestAC_012_11_DatabaseDown` |
| AC-012-12 | §10.1 | `TestAC_011_09_Contract` |

## Open questions

None.
