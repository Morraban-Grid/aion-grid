# 031 — Cron schedules
Status: Planned
Phase: 3 · Requirements: FR-013, FR-014, FR-015 · ADRs: ADR-0021, ADR-0115, ADR-0116

## Context and goal

Today a task is created only when a client asks for it. This feature adds recurring tasks: a client stores a
schedule (a cron expression, a time zone and the data of a task), and the scheduler creates a regular task
each time the expression says so. The table `cron_schedules` exists since spec 008; nothing uses it. Only
one scheduler fires ticks at a time, chosen with a PostgreSQL advisory lock, so that running several
schedulers never duplicates a task.

## Scope

In scope:

- The endpoints `GET /api/v1/schedules`, `POST /api/v1/schedules`, `GET`, `PATCH` and `DELETE
  /api/v1/schedules/{id}`, and `POST /api/v1/schedules/{id}/pause` and `/resume`, with the scopes
  `schedules:read` and `schedules:write` (ADR-0115).
- The rules of ADR-0116: expressions, time zones, late and missed ticks, the task created by a tick, the
  failed ticks and the reserved prefix `system.`.
- The leader election with an advisory lock, and the loop of the leader in the `scheduler` role.
- An audit entry for each change of a schedule.
- One migration: an index for the due schedules.
- `api/openapi.yaml`, the README and the traceability.

Out of scope:

- The retention job `system.retention` (spec 032) and the audit API (spec 032).
- The dashboard screen (spec 048) and the roles of users (spec 040).
- A history of the ticks, and seconds or `@every` in the expressions.

## User stories

- As an API client, I want to store a schedule, so that a task is created for me every day without a call.
- As an operator, I want to pause a schedule, so that it stops creating tasks while I fix something.
- As an operator, I want several schedulers to run without duplicating a tick, so that a failure of one does
  not stop the schedules.

## Acceptance criteria

- AC-031-01 — Given `POST /schedules` with a valid `name`, `cron_expr`, `task_type`, optional `timezone`
  (default `UTC`), `payload` (default `{}`) and `priority` (default `default`), then the answer is 201 with the
  schedule as `GET /schedules/{id}` shows it (`id`, `name`, `cron_expr`, `timezone`, `task_type`, `payload`,
  `priority`, `paused` false, `last_fired_at` null and `next_fire_at`, the next tick after now), it is stored,
  and an audit entry `create` with the actor of the client is written.
- AC-031-02 — Given a body that is not valid, then the answer is 422 `invalid_input` naming every wrong field:
  an expression that does not have 5 fields or has a value out of range, `@every`, an unknown time zone, a task
  type that is not registered, a payload that does not fit the schema of the type or is over the maximum
  size, an unknown priority, a name that is empty, over 100 characters or that starts with `system.`, and
  fields that do not exist; a body that is not JSON is 400. Nothing is stored.
- AC-031-03 — Given a name that is already used, then the answer is 409 and nothing changes.
- AC-031-04 — Given `GET /schedules/{id}`, then it shows the schedule; an unknown or malformed id is 404.
  Given `GET /schedules`, then it lists the schedules by name with `limit` (1 to 200, default 50) and
  `cursor`, as the task list does.
- AC-031-05 — Given `PATCH /schedules/{id}` with some of `name`, `cron_expr`, `timezone`, `task_type`,
  `payload` and `priority`, then only those change, with the same checks as the creation applied to the
  schedule as it would be (so a new type needs a payload that fits it); if the expression or the time zone
  changes and the schedule is not paused, `next_fire_at` is calculated again from now; an empty body or `paused`
  or `next_fire_at` in it is 422; an audit entry `update` is written; an unknown id is 404 and a name already
  used is 409.
- AC-031-06 — Given `POST /schedules/{id}/pause`, then `paused` is true and `next_fire_at` is null; given
  `/resume`, then `paused` is false and `next_fire_at` is the next tick after now, without making up for the
  time paused. Both answer 200 with the schedule, an audit entry `pause` or `resume` is written only when the
  state changed, and an unknown id is 404.
- AC-031-07 — Given `DELETE /schedules/{id}`, then the answer is 204, the schedule is gone, the tasks that it
  created stay, an audit entry `delete` is written, and a second call is 404.
- AC-031-08 — Given a client without the scope, then the reads need `schedules:read` and the changes
  `schedules:write` (403 `forbidden` otherwise, 401 without a token), and the table of scopes of the module
  matches `api/openapi.yaml`.
- AC-031-09 — Given the leader and a schedule that is not paused, when its `next_fire_at` has come and is at
  most one minute ago, then exactly one task is created with the type, payload and priority of the schedule,
  for the client `cron:<name>`, in the same way as a submission (status `pending` with its outbox event, and
  its audit entry); `last_fired_at` is the tick, `next_fire_at` is the next tick after now, and the log says
  `schedule fired` with the schedule and task ids.
- AC-031-10 — Given a schedule with a time zone, then its ticks are the instants of that zone: `0 9 * * *` in
  `Europe/Madrid` is 08:00 UTC in winter and 07:00 UTC in summer, and `0 9 * * *` in `UTC` is always 09:00 UTC.
- AC-031-11 — Given a tick that is due and more than one minute late, then no task is created, `next_fire_at`
  moves to the next tick in the future, and the log says `schedule ticks skipped` with the schedule id.
- AC-031-12 — Given two schedulers, then only the one that holds the lock fires; both running never create two
  tasks for the same tick; when the leader stops or loses its connection to the database, the other becomes the
  leader within a few polls and fires the ticks that are due; the lock is released when a scheduler exits.
- AC-031-13 — Given a schedule whose task cannot be created (its type is no longer registered or its payload
  no longer fits), then an error is logged with the schedule id and the reason, no task is created, the schedule
  moves to its next tick, and the other schedules fire as usual. If it is the database that fails, nothing is
  changed and the tick is tried again in the next poll.
- AC-031-14 — Given a schedule that is paused or deleted, then it never fires, including one that is deleted or
  paused at the moment that it is due.
- AC-031-15 — Given the settings, then `AION_CRON_POLL` (default `1s`) says how often the leader looks for due
  schedules, and a value that is not a positive duration stops the start and names the variable.
- AC-031-16 — Given the database is down, then every endpoint answers 500 `internal` without secrets, and the
  endpoints agree with `api/openapi.yaml` (contract test).

## Edge cases and errors

- A schedule that is `paused` when it is created (`paused: true` in the body) has `next_fire_at` null.
- The task of a tick that is invalid at the moment of the tick does not stop the loop of the leader.
- Two ticks of the same schedule in one round (an expression every minute after a long pause) are never both
  fired: the late one is skipped by AC-031-11.
- A scheduler that is not the leader still publishes the outbox, releases delayed tasks and detects lost
  workers; only the cron ticks need the lock.

## Non-functional notes

- A tick is fired within about one poll (1 s) of its minute.
- The loop of the leader uses the index of the due schedules, not a scan of the table.
- The payload of a schedule is never written to a log.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-031-01 | FR-013 | `TestAC_031_01_CreateTakesDefaults`, `TestAC_031_01_CreatePaused`, `TestAC_031_01_04_CreateAndRead` |
| AC-031-02 | FR-013 | `TestAC_031_02_Names`, `TestAC_031_02_Validation`, `TestAC_031_02_CreateNamesEveryWrongField`, `TestAC_031_02_03_InvalidAndDuplicate` |
| AC-031-03 | FR-013 | `TestAC_031_03_NameInUse`, `TestAC_031_02_03_InvalidAndDuplicate` |
| AC-031-04 | FR-013 | `TestAC_031_04_ListByNameWithCursor`, `TestAC_031_04_GetUnknown`, `TestAC_031_01_04_CreateAndRead` |
| AC-031-05 | FR-013 | `TestAC_031_05_PatchChangesOnlyWhatIsSent`, `TestAC_031_05_PatchRecalculatesTheTickWhenTheTimeZoneChanges`, `TestAC_031_05_PatchIsCheckedAsTheScheduleWouldBe`, `TestAC_031_05_PatchUnknownAndNameInUse`, `TestAC_031_05_PatchOfAPausedScheduleKeepsNoTick`, `TestAC_031_05_06_07_ChangePauseResumeDelete` |
| AC-031-06 | FR-013 | `TestAC_031_06_PauseAndResume` (domain and app), `TestAC_031_05_06_07_ChangePauseResumeDelete` |
| AC-031-07 | FR-013 | `TestAC_031_07_Delete`, `TestAC_031_05_06_07_ChangePauseResumeDelete` |
| AC-031-08 | FR-013 | `TestAC_031_08_Scopes`, `TestAC_014_10_ScopesMatchContract` |
| AC-031-09 | FR-014 | `TestAC_031_09_FiresADueTick`, `TestAC_031_09_TheKeyOfATickDoesNotChangeWithTheBody`, `TestAC_031_09_TheBatchLimitBoundsARound`, `TestAC_031_09_DueAndOnTime`, `TestAC_031_09_FiredAndSkipped`, `TestAC_031_09_ADueScheduleCreatesATask`, `TestDueSchedulesHaveAPartialIndex` |
| AC-031-10 | FR-014 | `TestAC_031_10_TicksFollowTheTimeZone` |
| AC-031-11 | FR-014 | `TestAC_031_11_ALateTickIsSkipped` (unit and integration), `TestAC_031_11_ATickExactlyOneMinuteLateStillFires` |
| AC-031-12 | FR-015 | `TestAC_031_12_OnlyTheLeaderFires`, `TestAC_031_12_ALockThatFailsIsAnErrorAndLeadershipIsLost`, `TestAC_031_12_OnlyTheLeaderFiresAndAnotherTakesOver` |
| AC-031-13 | FR-014 | `TestAC_031_13_ATaskThatCannotBeCreatedMovesOn`, `TestAC_031_13_ADatabaseErrorChangesNothingAndIsTriedAgain`, `TestAC_031_13_AStoredExpressionThatCannotBeReadPausesTheSchedule`, `TestAC_031_13_14_FailedAndPausedSchedules` |
| AC-031-14 | FR-014 | `TestAC_031_14_PausedAndFutureSchedulesDoNotFire`, `TestAC_031_13_14_FailedAndPausedSchedules` |
| AC-031-15 | FR-014 | `TestAC_031_15_CronPoll` |
| AC-031-16 | FR-013 | `TestAC_031_16_DatabaseErrorsAreNotHidden`, `TestAC_031_16_DatabaseDown` |

## Open questions
- None.
