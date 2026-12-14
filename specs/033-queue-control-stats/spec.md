# 033 — Queue pause/resume and the stats of queues and workers
Status: In progress
Phase: 3 · Requirements: FR-031, FR-032, FR-034 (queue actions) · ADRs: ADR-0120, ADR-0121, ADR-0122

## Context and goal

The eight queues (`go.*` and `py.*`, four priorities each) exist since spec 017, and the workers register
and send heartbeats since spec 027, but an operator cannot see what is waiting in a queue, which workers are
alive, or stop a queue that is causing trouble. This feature adds `GET /queues`, `POST /queues/{name}/pause`
and `/resume`, and `GET /workers`. It is the data that the dashboard of phase 5 will show.

## Scope

In scope:

- `GET /api/v1/queues`: the eight queues with their depth per state, what they processed today and their
  latency (ADR-0121).
- `POST /api/v1/queues/{name}/pause` and `/resume`, kept by Asynq in Redis (ADR-0120), with an audit entry.
- `GET /api/v1/workers` with filters and cursor pagination.
- The scopes `queues:read`, `queues:write` and `workers:read` (ADR-0122).
- `api/openapi.yaml`, the README and the traceability.

Out of scope:

- Real-time updates of these data (spec 034) and the dashboard screens (phase 5).
- Metrics for Prometheus (phase 6) and a history of the stats: only the numbers of now are given.
- Pausing one task type, one client or one worker; changing the weights of the queues.
- Roles `admin` and `viewer` (phase 5): until then the scopes decide.

## User stories

- As an operator, I want to see how many tasks wait, run or failed in each queue, so that I know if the
  system is healthy.
- As an operator, I want to pause a queue and resume it later, so that I can stop a problem without losing
  tasks.
- As an operator, I want to see the workers, their state and their last heartbeat, so that I know who is
  working and who was lost.

## Acceptance criteria

- AC-033-01 — Given `GET /queues` with the scope `queues:read`, then the answer is 200 with exactly eight
  queues in a fixed order (`go.critical`, `go.high`, `go.default`, `go.low`, then the same for `py`), each with
  `name`, `runtime`, `priority`, `weight` (8, 4, 2, 1), `paused`, `depth`, `processed_today`, `failed_today`
  and `latency_seconds`; a queue that Redis does not know yet appears with zeros and `paused` false.
- AC-033-02 — Given tasks in different states, then `depth` has the numbers `pending`, `active`, `scheduled`,
  `retry` and `archived` of each queue, and they agree with the tasks that were published to it; the tasks of
  one queue are not counted in another; `latency_seconds` is the age of the oldest pending task and 0 when
  there is none.
- AC-033-03 — Given `POST /queues/{name}/pause` with the scope `queues:write`, then the answer is 200 with the
  queue as `GET /queues` shows it and `paused` true; the workers stop taking new tasks from that queue, tasks
  that already run end normally, and the tasks of the other queues keep running.
- AC-033-04 — Given a paused queue, then new tasks for it are still accepted and published, they stay
  `queued` (`pending` in the queue) and none of them runs until the queue is resumed; the queue stays paused
  when a worker or the API restarts.
- AC-033-05 — Given `POST /queues/{name}/resume`, then the answer is 200 with `paused` false and the tasks
  that waited run, in the order of their queue.
- AC-033-06 — Given a queue that is already paused (or already active), then pausing (or resuming) it again is
  200 and changes nothing.
- AC-033-07 — Given a name that is not one of the eight queues, then pause and resume answer 404 `not_found`
  and write nothing, whatever characters the name has.
- AC-033-08 — Given a pause or a resume that succeeds, then one audit entry is written with `entity` `queue`,
  `entity_id` the name, `action` `pause` or `resume`, `from_state` and `to_state` each `active` or `paused`
  (the real state before and after) and `actor` the client; a repeated call writes an entry whose two states
  are equal; a request that fails writes nothing.
- AC-033-09 — Given `GET /workers` with the scope `workers:read`, then the answer is 200 with the workers
  newest first (by `started_at`, then by `id`), each with `id`, `runtime`, `host`, `queues`, `concurrency`,
  `status` (`active`, `draining`, `lost`, `stopped`), `last_heartbeat_at`, `running_count` and `started_at`;
  there is no secret or token in it.
- AC-033-10 — Given the filters `status` and `runtime`, then only the workers that match both are listed;
  a value that is not a status or a runtime is 422 naming the field; given `limit` (1 to 200, default 50) and
  `cursor`, then the pages follow each other without repeating or skipping a worker, and a `limit` out of
  range or a cursor that this API did not make is 422.
- AC-033-11 — Given a client without the scope that the route needs (including one with only `tasks:read`),
  then the answer is 403 `forbidden`, and 401 without a token; the table of scopes matches
  `api/openapi.yaml`.
- AC-033-12 — Given Redis is down, then `GET /queues`, pause and resume answer 503 `unavailable` and nothing is
  written to the audit log; given the database is down, then `GET /workers` answers 500 `internal`, with no
  secrets; the endpoints agree with `api/openapi.yaml` (contract test).
- AC-033-13 — Given the audit entry cannot be written after the queue changed, then the answer is 500
  `internal`, the queue keeps its new state, and the same call repeated writes the entry.

## Edge cases and errors

- A paused queue still takes the tasks that the outbox publishes: pausing never loses a task.
- Pausing a queue does not stop the task that already runs, and does not cancel anything.
- A queue is paused for all the workers at once, of both runtimes that consume it, because Asynq keeps the
  state in Redis.
- If Redis loses its data, the queues are active again and the stats start from zero; the tasks come back
  through the outbox rules of the earlier specs, not through this one.
- `processed_today` and `failed_today` are the daily counters of Asynq and restart at 00:00 UTC.
- A worker that was lost or stopped stays in the list until the cleanup of spec 027 deletes it.

## Non-functional notes

- `GET /queues` asks Redis eight times at most and never scans the tasks table.
- `GET /workers` uses the index `(status, last_heartbeat_at)` or a scan of a table that stays small; it never
  reads the tasks table.
- No answer has payloads, results or the content of a task.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-033-01 | FR-032 | `TestAC_033_01_AllQueuesInOrder`, `TestAC_033_01_02_ListHasTheEightQueues`, `TestAC_033_01_ListHasEightQueues`, `TestAC_033_01_AnUnknownQueueHasZeros`, `TestAC_033_01_02_ListTheQueues` |
| AC-033-02 | FR-032 | `TestAC_033_02_TheDepthIsPerQueue`, `TestAC_033_02_ProcessedAndFailedToday`, `TestAC_033_01_02_ListTheQueues` |
| AC-033-03 | FR-031 | `TestAC_033_03_05_06_PauseAndResume`, `TestAC_033_03_04_APausedQueueRunsNothing`, `TestAC_033_03_05_08_PauseAndResumeAreAudited`, `TestAC_033_03_04_05_08_PauseHoldsTheTasksAndResumeReleasesThem` |
| AC-033-04 | FR-031 | `TestAC_033_03_04_APausedQueueRunsNothing`, `TestAC_033_03_04_05_08_PauseHoldsTheTasksAndResumeReleasesThem` |
| AC-033-05 | FR-031 | `TestAC_033_03_05_06_PauseAndResume`, `TestAC_033_03_05_08_PauseAndResumeAreAudited`, `TestAC_033_03_04_05_08_PauseHoldsTheTasksAndResumeReleasesThem` |
| AC-033-06 | FR-031 | `TestAC_033_03_05_06_PauseAndResume`, `TestAC_033_06_08_RepeatingIsAllowed`, `TestAC_033_06_08_RepeatingChangesNothing` |
| AC-033-07 | FR-031 | `TestAC_033_07_ParseQueue`, `TestAC_033_07_UnknownQueue` (app and API) |
| AC-033-08 | FR-034 | `TestAC_033_03_05_08_PauseAndResumeAreAudited`, `TestAC_033_06_08_RepeatingIsAllowed`, `TestAC_033_03_04_05_08_PauseHoldsTheTasksAndResumeReleasesThem`, `TestAC_033_06_08_RepeatingChangesNothing` |
| AC-033-09 | FR-032 | `TestAC_033_09_10_ListWorkers`, `TestAC_033_09_ARunningWorkerIsListed`, `TestAC_033_10_PagesFollowEachOther` |
| AC-033-10 | FR-032 | `TestAC_033_10_PagesFollowEachOther`, `TestAC_033_10_DefaultLimitAndFilters`, `TestAC_033_10_InvalidRequests`, `TestAC_033_10_ExplicitEmptyValuesAreInvalid`, `TestAC_033_09_10_ListWorkers` |
| AC-033-11 | FR-031, FR-032 | `TestAC_033_11_Scopes` (handler and API), `TestAC_033_11_NoPrincipalIsUnauthenticated`, `TestAC_014_10_ScopesMatchContract` |
| AC-033-12 | FR-031, FR-032 | `TestAC_033_12_ListWhenTheBrokerFails`, `TestAC_033_12_BrokerDownWritesNoAudit`, `TestAC_033_12_ListerErrors`, `TestAC_033_12_RedisDown`, `TestAC_033_12_RedisAndDatabaseDown`, `TestAC_011_09_Contract` |
| AC-033-13 | FR-034 | `TestAC_033_13_AuditFailureKeepsTheState`, `TestAC_033_13_AuditFailureKeepsThePause` |

## Open questions
- None.
