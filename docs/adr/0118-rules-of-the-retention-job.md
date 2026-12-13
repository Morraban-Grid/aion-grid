# ADR-0118 — Rules of the retention job
Status: Accepted
Date: 2026-12-13
## Context
FR-035: a built-in recurring task deletes old data. ADR-0037 chose the own cron of spec 031. Several details
are not in the requirements.
## Decision
- The job is a task of the type `system.retention` (runtime `go`, payload `{}`), created each day by the
  schedule `system.retention` and run by a Go worker like any task, so it has attempts, retries and history.
  A client may also submit it: it is idempotent and only deletes what is already old.
- It deletes, older than `AION_RETENTION_DAYS` (30 by default): the tasks that ended (`succeeded`, `failed`,
  `dead` or `cancelled`) by the time of their last change, with their executions, outbox events and
  idempotency keys (they go with the task); the audit entries by their time; the outbox events that were
  published; and the idempotency keys that expired. A task that has not ended is never deleted.
- It works in batches of 1000 rows, one transaction per batch, until nothing is left to delete, and it checks
  its context between batches, so a stop of the worker leaves a consistent database. Running it twice is safe.
- Its result is the number of rows deleted per kind, and the log says `retention done` with the same numbers.
- The schedule is created by a migration, with a fixed ID, `0 3 * * *` in `UTC`, priority `low`, and its first
  tick at the next 03:00 UTC (ADR-0119).
## Alternatives considered
Running the deletion inside the leader scheduler (no retries or history); keeping the tasks for ever; deleting
by the age of the creation time (a long task would lose its history while it runs).
## Consequences
The tasks table does not grow without limit. A worker is needed for the cleaning to run. Rows deleted are
gone: there is no archive.
