# 013 — Query tasks
Status: In progress
Phase: 1 · Requirements: FR-006, FR-007, FR-008, NFR-007 · ADRs: ADR-0025, ADR-0082, ADR-0092, ADR-0093, ADR-0094

## Context and goal

Once a task is submitted, the client has to be able to see what happened to it. This feature adds
the three read endpoints: one task, a filtered list and the attempts of a task.

## Scope

In scope:

- `GET /api/v1/tasks/{id}`, `GET /api/v1/tasks` and `GET /api/v1/tasks/{id}/executions`, added to
  `api/openapi.yaml`.
- Filters by status, type, priority and creation time, and cursor pagination (spec 009).

Out of scope:

- Authentication and the `tasks:read` scope (spec 014); ADR-0093 leaves the endpoints open until
  then.
- Writing executions (spec 019) and changing a task (specs 019, 025, 028).
- The DLQ view (spec 027), free-text search and sorting options.
- Real-time updates (spec 034).

## User stories

- As a client developer, I want to read a task by its identifier, so that I know its state and
  result.
- As an operator, I want to list tasks by status, type, priority and date, so that I find the ones
  I care about.
- As an operator, I want to see every attempt of a task, so that I understand why it failed.

## Acceptance criteria

- AC-013-01 — Given a stored task, when it is requested by its identifier, then the answer is 200 with the fields of ADR-0094, including payload, result and times.
- AC-013-02 — Given an identifier that is not a task, malformed or not, when it is requested, then the answer is 404.
- AC-013-03 — Given stored tasks, when they are listed without filters, then the answer is 200 with the newest first, at most 50 items, in the summary form of ADR-0094 and without payload or result.
- AC-013-04 — Given more tasks than the page size, when the pages are followed through `next_cursor`, then every task appears once, in order, even when several have the same creation time, and the last page has a null `next_cursor`.
- AC-013-05 — Given the filters status, type, priority, `created_from` and `created_to`, when they are used alone or together, then only the tasks that fit all of them are listed.
- AC-013-06 — Given an unknown status or priority, a time that is not RFC 3339, a `created_from` after `created_to`, a `limit` outside 1 to 200 or a cursor that is not valid, when the list is requested, then the answer is 422 naming each wrong field.
- AC-013-07 — Given no task fits, when the list is requested, then the answer is 200 with an empty list and a null `next_cursor`.
- AC-013-08 — Given a task with executions, when its executions are requested, then they are listed from the first attempt to the last with the fields of ADR-0094; a task without them gives an empty list, and an identifier that is not a task gives 404.
- AC-013-09 — Given the database is unreachable, when any of them is requested, then the answer is a 500 problem without internal details.
- AC-013-10 — Given the contract tests, when they run, then the three endpoints against a real database match `api/openapi.yaml`.

## Edge cases and errors

- Tasks created while someone follows the pages may or may not appear; pages never repeat a task.
- `created_to` is not included, so `created_from = created_to` gives an empty list, which is not an
  error.
- Times in the answer are RFC 3339 in UTC.
- Errors and logs never include payloads or results.

## Non-functional notes

- Security: no token until spec 014 (ADR-0093).
- Performance: queries use the existing indexes by status and by type; no index is added. The
  limits of NFR-001 are measured in Phase 7.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-013-01 | FR-006 | `TestAC_013_01_GetTask` (unit and integration) |
| AC-013-02 | FR-006 | `TestAC_013_02_NotATask`, `TestQueriesNotFound` |
| AC-013-03 | FR-007 | `TestAC_013_03_ListNewestFirst`, `TestListItem` |
| AC-013-04 | FR-007 | `TestAC_013_04_Pages`, `TestListPageLogic` |
| AC-013-05 | FR-007 | `TestAC_013_05_Filters`, `TestListAcceptsEveryFilter` |
| AC-013-06 | FR-007 | `TestAC_013_06_InvalidQuery`, `TestInvalidTimeFilterIs422` |
| AC-013-07 | FR-007 | `TestAC_013_03_ListNewestFirst`, `TestListPageLogic` |
| AC-013-08 | FR-008 | `TestAC_013_08_Executions`, `TestAC_013_08_ExecutionsShape`, `TestHistory` |
| AC-013-09 | NFR-007 | `TestAC_013_09_DatabaseDown` |
| AC-013-10 | §10.1 | `TestAC_011_09_Contract` |

## Open questions

None.
