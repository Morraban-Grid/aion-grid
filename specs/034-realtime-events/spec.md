# 034 — Real-time events (Redis pub/sub and SSE)
Status: In progress
Phase: 3 · Requirements: FR-043 (server side), section 10.2 `GET /events` · ADRs: ADR-0123, ADR-0124, ADR-0125

## Context and goal

The dashboard of phase 5 has to show tasks, queues and workers as they change, without asking every second.
This feature makes every process publish small notifications to a Redis channel, and makes the API role stream
them to the clients with Server-Sent Events (SSE) on `GET /api/v1/events`. An event only says that something
changed; the client reads the details through the REST endpoints that exist.

## Scope

In scope:

- The events `task.status_changed`, `worker.updated` and `queue.stats`, published to the Redis channel
  `aion:events` (ADR-0123).
- The hub of each API instance, which subscribes to the channel and gives each event to its SSE clients, and the
  endpoint `GET /api/v1/events` (ADR-0124).
- The scope `events:read` (ADR-0125).
- Settings `AION_EVENTS_QUEUE_POLL`, `AION_SSE_HEARTBEAT` and `AION_SSE_MAX_CLIENTS`.
- `api/openapi.yaml`, the README and the traceability.

Out of scope:

- The dashboard and its client of SSE (phase 5), and the roles `admin` and `viewer`.
- Replaying what a client missed, filters of events by type or task, and a history of events.
- Metrics of the stream (phase 6) and other transports such as WebSocket.
- Events for schedules, the audit log and the other entities.

## User stories

- As an operator, I want the screens to change when a task, a queue or a worker changes, so that I do not have to
  reload them.
- As a dashboard, I want one stream of small events and to read the details myself, so that the stream never
  carries sensitive data.

## Acceptance criteria

- AC-034-01 — Given any event, then it is published to the Redis channel `aion:events` as JSON with `type`,
  `at` (RFC 3339, UTC) and `data`, and the stream sends the same JSON as the `data` of an SSE message whose `event`
  is the `type`.
- AC-034-02 — Given a task changes its status (submitted, queued, scheduled, released, started, retried,
  succeeded, failed, dead, cancelled, retried or discarded from the DLQ), then one `task.status_changed` event is
  published with `data` `task_id`, `from` (empty for a new task) and `to`; it is published only after the change was
  committed, and never when the change was rolled back.
- AC-034-03 — Given a worker registers, drains, is marked lost or stops, or its status changes in any other way,
  then one `worker.updated` event is published with `worker_id` and `status`; a heartbeat that does not change the
  status publishes nothing.
- AC-034-04 — Given the scheduler role runs, then every `AION_EVENTS_QUEUE_POLL` (default 5 s) it publishes one
  `queue.stats` event for each queue whose stats changed since its last publication, with the same fields as an
  item of `GET /queues`; the first poll publishes the eight queues; a poll without changes publishes nothing.
- AC-034-05 — Given Redis does not accept the publication, then the operation that caused the event is not
  affected (the task is submitted, the worker keeps running, the queue is paused) and the failure is logged without
  the content of the event; the event is lost.
- AC-034-06 — Given `GET /api/v1/events` with the scope `events:read`, then the answer is 200 with
  `Content-Type: text/event-stream`, `Cache-Control: no-cache` and no buffering by proxies, and the client receives
  every event published after it connected, in order, and none published before.
- AC-034-07 — Given no event for `AION_SSE_HEARTBEAT` (default 15 s), then the stream sends a comment line
  (`: heartbeat`) so that connections are kept open.
- AC-034-08 — Given several clients, on one API instance or on several, then every client receives every event.
- AC-034-09 — Given a client that does not read, then when its buffer of 64 events is full its stream is closed,
  and the other clients keep receiving every event without delay.
- AC-034-10 — Given `AION_SSE_MAX_CLIENTS` (default 1000) open streams on an instance, then one more request is
  503 `unavailable` and the open streams are not affected; when one closes, a new one is accepted.
- AC-034-11 — Given a client without the scope `events:read` (including one with only `tasks:read`), then the
  answer is 403 `forbidden`, and 401 without a token; the table of scopes matches `api/openapi.yaml`.
- AC-034-12 — Given a client that disconnects, then its slot is freed; given the API role is stopped, then all
  the streams end within the shutdown grace and the process exits with code 0.
- AC-034-13 — Given the subscription of an instance to Redis is lost, then the instance subscribes again by
  itself, within 5 s of Redis being back, keeps the streams open, and sends every client the event
  `stream.reset` so that it reads the state again; the events of the gap are lost.
- AC-034-14 — Given any event, then `data` has only identifiers, statuses, the numbers of a queue and times; it
  never has a payload, a result, an error text, a name of a client or a token.
- AC-034-15 — Given `api/openapi.yaml`, then `GET /events` is described with the media type `text/event-stream`,
  and the contract test skips only that operation, because its answer never ends.

## Edge cases and errors

- A client that connects while Redis is down gets the stream open, with heartbeats, and receives events as soon as
  the subscription works again.
- The events are published after the commit, so a client that reads the REST endpoint after an event always sees
  the change.
- Two schedulers both publish `queue.stats`; the repeats are harmless, as events are notifications.
- A client that reconnects does not receive what it missed (`Last-Event-ID` is ignored): it reads the state.
- A name or text of a client is never in an event (AC-034-14), so the stream needs no filter by client.

## Non-functional notes

- An event is small (under 1 KiB). Publishing never waits for a client; the Redis publication has a timeout of
  1 s.
- Each API instance has one Redis subscription, however many clients it serves.
- The stream is read-only and costs no database query.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-034-01 | FR-043 | `TestAC_034_01_PublishesTheEncodedEvent`, `TestAC_034_01_TheEventIsJSONWithTypeTimeAndData`, `TestAC_034_01_02_06_14_ASubmittedTaskIsAnEvent`, `TestAC_034_06_01_TheStreamHasTheHeadersAndTheFramesOfSSE` |
| AC-034-02 | FR-043 | `TestAC_034_02_ATaskEntryBecomesATaskEvent`, `TestAC_034_02_OtherEntitiesAndFailedAppendsPublishNothing`, `TestAC_034_02_AfterCommitRunsOnlyWhenTheTransactionCommits`, `TestAC_034_02_AfterCommitOutsideATransactionRunsAtOnce` |
| AC-034-03 | FR-043 | `TestAC_034_03_WorkerChangesBecomeWorkerEvents`, `TestAC_034_03_AHeartbeatThatKeepsTheStatusPublishesNothing`, `TestAC_034_03_AWorkerThatStartsAndStopsIsAnEvent` |
| AC-034-04 | FR-043 | `TestAC_034_04_TheFirstRoundPublishesEightQueuesAndAQuietRoundNone`, `TestAC_034_04_OnlyTheQueuesThatChangedArePublished`, `TestAC_034_04_TheQueueEventHasTheFieldsOfTheQueueList`, `TestAC_034_04_TheSchedulerPublishesTheQueuesThatChange` |
| AC-034-05 | FR-043 | `TestAC_034_05_AFailureIsLoggedWithoutTheContentAndNotReturned`, `TestAC_034_05_ARedisThatFailsDoesNotFailTheOperation` |
| AC-034-06 | FR-043 | `TestAC_034_06_08_EveryClientGetsEveryEventInOrder`, `TestAC_034_06_AClientDoesNotGetWhatCameBeforeItJoined`, `TestAC_034_06_07_ANewClientGetsOnlyWhatComesAfterAndHeartbeats` |
| AC-034-07 | FR-043 | `TestAC_034_07_ASilentStreamSendsAHeartbeat`, `TestAC_034_06_07_ANewClientGetsOnlyWhatComesAfterAndHeartbeats` |
| AC-034-08 | FR-043 | `TestAC_034_06_08_EveryClientGetsEveryEventInOrder`, `TestAC_034_08_EveryClientOfEveryInstanceGetsTheEvent` |
| AC-034-09 | FR-043 | `TestAC_034_09_ASlowClientIsClosedAndTheOthersKeepGoing` |
| AC-034-10 | FR-043 | `TestAC_034_10_TheLimitOfClientsAndTheSlotThatIsFreed`, `TestAC_034_10_TheRequestAfterTheLimitIs503AndAClosedStreamFreesItsSlot`, `TestAC_034_10_TheLimitOfStreams` |
| AC-034-11 | FR-043 | `TestAC_034_11_TheRouteNeedsTheScope`, `TestAC_034_11_TheStreamNeedsTheScope`, `TestAC_014_10_ScopesMatchContract` |
| AC-034-12 | FR-043 | `TestAC_034_12_CloseEndsEveryStreamAndRefusesNewOnes`, `TestAC_034_12_TheStopEndsTheStreams` |
| AC-034-13 | FR-043 | `TestAC_034_13_ALostSubscriptionIsRestoredAndTheClientsAreToldToReset` (hub and integration) |
| AC-034-14 | FR-043 | `TestAC_034_02_ATaskEntryBecomesATaskEvent`, `TestAC_034_01_02_06_14_ASubmittedTaskIsAnEvent` |
| AC-034-15 | FR-043 | `TestAC_034_15_TheContractDescribesTheStream`, `TestAC_011_09_Contract` |

## Open questions
- None.
