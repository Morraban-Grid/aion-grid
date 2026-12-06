# ADR-0094 — Shapes of the task queries
Status: Accepted
Date: 2026-12-06
## Context
The design lists the task queries (§10.2) and the filters (FR-007) but not the fields of each
answer, the order of the list, how the filters are written or how a malformed identifier answers.
## Decision
- Task, `GET /tasks/{id}`: `id`, `type`, `status`, `priority`, `payload`, `process_at`,
  `timeout_seconds`, `max_retries`, `attempt_count`, `result`, `result_refs`, `last_error`,
  `client_id`, `trace_id`, `created_at`, `updated_at`, `finished_at`. A field without a value is
  `null`. The idempotency key is not shown.
- Task list item: `id`, `type`, `status`, `priority`, `attempt_count`, `last_error`, `process_at`,
  `created_at`, `updated_at`, `finished_at`. It has neither payload nor result, which can be large.
- The list is ordered from the newest to the oldest task (`created_at`, then `id`).
- Filters `status`, `type`, `priority`, `created_from` (included) and `created_to` (not included)
  take one value each and combine with "and". `created_*` are RFC 3339 times. Unknown query
  parameters are ignored.
- An identifier that is not a task, including a malformed one, answers 404.
- Executions, `GET /tasks/{id}/executions`: all of them in one page, from the first attempt to
  the last, with `id`, `attempt_number`, `worker_id`, `started_at`, `finished_at`, `outcome` and
  `error`; no `limit` or `cursor`. Nothing records executions before spec 019, so the list is empty
  until then.
## Alternatives considered
Payload in the list; several values per filter; 400 or 422 for a malformed identifier; paginating
executions (a task has at most 101 of them).
## Consequences
A client that wants the payload or the result reads the task. The filter `status=failed` and
`status=dead` are separate queries until the DLQ endpoint of spec 027.
