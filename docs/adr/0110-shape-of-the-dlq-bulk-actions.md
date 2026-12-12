# ADR-0110 — Shape of the DLQ bulk actions
Status: Accepted
Date: 2026-12-12
## Context
FR-024 lets an admin retry or discard the tasks of the DLQ "individually or in bulk" and §10.2 gives
the body as `{ids: [...]}` or `{filter: {...}}`, without saying how big a bulk can be, which filters
exist or what happens when some tasks cannot be changed.
## Decision
- The body has exactly one of `ids` (1 to 500 task identifiers) or `filter`
  (`status` = `failed` or `dead`, `type`, `created_from`, `created_to`, with the meaning they have in
  ADR-0094). An empty filter `{}` means the whole DLQ. Both, neither, or a wrong value answers 422.
- One call changes at most 500 tasks, the oldest first when a filter is used. The answer says how
  many tasks still match the filter, so the caller repeats the call until it is 0.
- The answer is always 200 and partial: `done` lists the identifiers changed and `skipped` lists
  `{id, reason}` for the ones that were not, with the reason `not_found` or `not_in_dlq` (it was
  retried or discarded by someone else, or never failed). A repeated call changes nothing.
- Each change is saved with its audit entry in one transaction per task, so a failure on one task
  does not undo the others.
## Alternatives considered
Only identifiers (the dashboard would send thousands); no limit (one very long transaction);
all-or-nothing (one stale identifier would block the whole action).
## Consequences
A client must read `skipped` and `remaining`. The limit of 500 keeps each call short.
