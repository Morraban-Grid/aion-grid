# 032 — Audit log API and retention job
Status: Planned
Phase: 3 · Requirements: FR-033 (read side), FR-034 (read side), FR-035 · ADRs: ADR-0037, ADR-0117, ADR-0118, ADR-0119

## Context and goal

The audit entries have been written since spec 011 (every change of a task, of a schedule, and the admin
actions of the DLQ), but nobody can read them. And nothing deletes old data, so the database grows without
limit. This feature adds `GET /audit` for the operator, and the built-in daily job that deletes what is older
than 30 days, run as a task by a Go worker on the schedule that spec 031 made possible.

## Scope

In scope:

- `GET /api/v1/audit` with filters and cursor pagination, scope `audit:read` (ADR-0117).
- The task type `system.retention`, its handler and the rules of ADR-0118.
- The built-in schedule `system.retention`, created by a migration, and its protection in the API of the
  schedules (ADR-0119).
- One migration for the schedule and the index of the audit list.
- `api/openapi.yaml`, the README and the traceability.

Out of scope:

- Audit entries for actions that do not exist yet (queue pause, users, OAuth clients): their specs write them.
- Archiving the deleted rows, and a dashboard screen for the audit log.
- Changing what is audited.

## User stories

- As an operator, I want to ask who changed what and when, so that I can follow a problem to its cause.
- As an operator, I want old data to be deleted by itself, so that the database does not grow for ever.

## Acceptance criteria

- AC-032-01 — Given `GET /audit` with the scope `audit:read`, then the answer is 200 with the entries newest
  first (by `at`, then by `id`), each with `id`, `entity`, `entity_id`, `action`, `from_state`, `to_state`,
  `actor`, `reason` and `at`; `from_state`, `to_state` and `reason` are `null` when they are empty; there is
  no payload of any task in it.
- AC-032-02 — Given the filters `entity`, `entity_id`, `action`, `actor`, `from` and `to` (RFC 3339, both
  inclusive), then only the entries that match all of them are listed; a filter that matches nothing gives an
  empty page; `from` after `to`, a time that is not RFC 3339, or an empty value is 422 naming the field.
- AC-032-03 — Given `limit` (1 to 200, default 50) and `cursor`, then the pages follow each other without
  repeating or skipping an entry, even when entries have the same time; the last page has no `next_cursor`; a
  `limit` out of range or a cursor that this API did not make is 422.
- AC-032-04 — Given a client without the scope `audit:read` (including one with only `tasks:read`), then the
  answer is 403 `forbidden`, and 401 without a token; the table of scopes matches `api/openapi.yaml`.
- AC-032-05 — Given the database is down, then `GET /audit` answers 500 `internal` without secrets, and the
  endpoint agrees with `api/openapi.yaml` (contract test).
- AC-032-06 — Given the registry of task types, then `system.retention` is in `GET /task-types` with the
  runtime `go` and a schema that accepts only `{}`, and a Go worker runs it.
- AC-032-07 — Given a migrated database, then the schedule `system.retention` exists with a fixed ID,
  `cron_expr` `0 3 * * *`, `timezone` `UTC`, task type `system.retention`, payload `{}`, priority `low`, not
  paused, and its `next_fire_at` is the next 03:00 UTC; applying the migration down removes it.
- AC-032-08 — Given the schedule `system.retention`, then `GET`, pause, resume and a change of `cron_expr` or
  `timezone` work as for any schedule, and `DELETE`, a change of `name`, `task_type`, `payload` or `priority`
  answer 409 and change nothing; any other schedule whose name starts with `system.` cannot be created
  (ADR-0116) and is protected in the same way.
- AC-032-09 — Given the task `system.retention` runs, then it deletes the tasks that ended
  (`succeeded`, `failed`, `dead`, `cancelled`) whose last change is older than `AION_RETENTION_DAYS`, with their
  executions, outbox events and idempotency keys, and it keeps every task that is newer or has not ended
  (`pending`, `scheduled`, `queued`, `running`, `retrying`), however old.
- AC-032-10 — Given the same run, then it deletes the audit entries older than the limit, the outbox events that
  were published before it, and the idempotency keys that have expired, and it keeps the newer ones.
- AC-032-11 — Given more rows than one batch (1000), then all of them are deleted, in several transactions; a
  run with nothing to delete succeeds and changes nothing; running it twice in a row is safe.
- AC-032-12 — Given the run ends, then its result has the number of rows deleted per kind (`tasks`,
  `audit_entries`, `outbox_events`, `idempotency_keys`) and the log says `retention done` with the same
  numbers; the log never has the content of a row.
- AC-032-13 — Given the worker is stopped (or the task is cancelled) in the middle of a run, then it stops
  between two batches, nothing is half deleted, and the next run continues; given the database fails, then the
  task fails and is retried like any task.
- AC-032-14 — Given `AION_RETENTION_DAYS` has another value, then the run uses it; the value is read when the
  job runs.
- AC-032-15 — Given a schedule tick of `system.retention`, then it creates the task through the schedules of
  spec 031 (client `cron:system.retention`), and the task of one day does not delete itself: it has not ended.

## Edge cases and errors

- A task that ended just under the limit is kept; one just over is deleted.
- Deleting a task never fails because of its audit entries: the audit log has no reference to it.
- The audit entries of the retention run itself are deleted by a later run, like the others.
- The retention job and a worker that is writing the same task cannot meet: only ended tasks are deleted, and
  an ended task is not written again (a retry of the DLQ moves it first out of the ended states in its own
  transaction).

## Non-functional notes

- A batch is 1000 rows, so each transaction is short and takes only row locks.
- The audit list uses an index on time and ID, not a scan of the table.
- `GET /audit` never returns the payload or the result of a task.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-032-01 | FR-033, FR-034 | `TestAC_032_01_02_03_ListFilterAndPage` |
| AC-032-02 | FR-033 | `TestAC_032_02_FiltersAreHandedOver`, `TestAC_032_01_02_03_ListFilterAndPage` |
| AC-032-03 | FR-033 | `TestAC_032_03_PageAndCursor`, `TestAC_032_03_InvalidPages`, `TestAC_032_01_02_03_ListFilterAndPage` |
| AC-032-04 | FR-034 | `TestAC_032_04_Scope`, `TestAC_014_10_ScopesMatchContract` |
| AC-032-05 | FR-033 | `TestAC_032_05_ReaderErrorsAreNotHidden`, `TestAC_032_05_DatabaseDown`, `TestAC_011_09_Contract` |
| AC-032-06 | FR-035 | `TestAC_011_01_ListTaskTypes`, `TestAC_026_06_07_TimeoutsOfTheRegisteredTypes`, `TestAC_032_06_OnlyAnEmptyPayload`, `TestAC_032_06_07_TheTypeAndTheBuiltInSchedule` |
| AC-032-07 | FR-035 | `TestAC_032_06_07_TheTypeAndTheBuiltInSchedule`, `TestAuditAndRetentionIndexes`, `TestAC_008_03_DownStatusUp` |
| AC-032-08 | FR-035 | `TestAC_032_08_ASystemScheduleCannotBeDeletedOrChangedInWhatItIs`, `TestAC_032_08_ASystemScheduleCanBePausedAndMoved`, `TestAC_032_08_TheBuiltInScheduleIsProtected` |
| AC-032-09 | FR-035 | `TestAC_032_09_to_15_TheScheduleRunsTheRetention`, `TestAC_032_09_10_11_DeletesInBatchesUntilNothingIsLeft` |
| AC-032-10 | FR-035 | `TestAC_032_09_to_15_TheScheduleRunsTheRetention`, `TestAC_032_09_10_11_DeletesInBatchesUntilNothingIsLeft` |
| AC-032-11 | FR-035 | `TestAC_032_09_10_11_DeletesInBatchesUntilNothingIsLeft`, `TestAC_032_09_to_15_TheScheduleRunsTheRetention` |
| AC-032-12 | FR-035 | `TestAC_032_09_10_11_DeletesInBatchesUntilNothingIsLeft`, `TestAC_032_09_to_15_TheScheduleRunsTheRetention` |
| AC-032-13 | FR-035 | `TestAC_032_13_StopsBetweenBatches`, `TestAC_032_13_ADatabaseErrorFailsTheTask` |
| AC-032-14 | FR-035 | `TestAC_032_14_TheDaysAreTheOnesOfTheHandler` |
| AC-032-15 | FR-035 | `TestAC_032_09_to_15_TheScheduleRunsTheRetention` |

## Open questions
- None.
