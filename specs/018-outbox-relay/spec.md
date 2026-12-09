# 018 — Outbox relay in `aion scheduler`
Status: In progress
Phase: 2 · Requirements: FR-016, FR-012, NFR-006 · ADRs: ADR-0011, ADR-0099, ADR-0100

## Context and goal

When a task is submitted it is stored as `pending` together with an `enqueue` event in the outbox
(spec 012). Nothing sends it to the queue yet. This feature makes `aion scheduler` take those events,
publish the tasks to the broker (spec 017) and mark them, so that no task reaches the broker without
a committed row and no committed task is lost (NFR-006). Nothing runs the tasks yet: the worker is
spec 019.

## Scope

In scope:

- A relay inside the role `aion scheduler`, polling every `AION_OUTBOX_POLL` and taking up to
  `AION_OUTBOX_BATCH` events (ADR-0100).
- For each `enqueue` event: publishing the job of the task to its queue, moving the task from
  `pending` to `queued` (or `scheduled` when `process_at` is in the future), recording an audit entry
  and marking the event as published, all in one transaction.
- Safe repetition after a crash (the broker already has the task) and safe concurrency of several
  relays (`FOR UPDATE SKIP LOCKED`).
- Behavior when the broker cannot be reached, and a clean stop on SIGTERM.
- Integration tests with PostgreSQL and Redis.

Out of scope:

- Waking the relay by LISTEN/NOTIFY, and `cancel` events (the cancellation spec).
- Releasing `scheduled` tasks at their time (spec 024) and cron (later).
- Workers that take the tasks (spec 019), retries and the dead letter queue.
- The metric of outbox lag (observability specs) and removing published events (retention).
- Leader election: the relay is safe with several instances, so it does not need it.

## User stories

- As a client, I want a task that was accepted to reach its queue, so that it will run.
- As an operator, I want to run several schedulers and stop one without losing or duplicating tasks,
  so that I can deploy without care.

## Acceptance criteria

- AC-018-01 — Given a task submitted through the API, when the scheduler runs, then its job is in the queue of its runtime and priority with the task id as its id, the task type, payload, trace context, timeout and maximum retries; the task is `queued`; its event is marked published; and an audit entry records the change from `pending` to `queued` by the scheduler.
- AC-018-02 — Given tasks of every priority, when they are published, then each job is in the queue of its priority (`go.critical`, `go.high`, `go.default`, `go.low`).
- AC-018-03 — Given a task with `process_at` in the future, when it is published, then the task is `scheduled`, and the job is not delivered before that time.
- AC-018-04 — Given a job that is already in the broker but its event is not marked (a crash between the two), when the relay runs, then the event is marked published, the task is `queued`, and there is still one job.
- AC-018-05 — Given many events and two relays running at the same time, when they finish, then every task was published exactly once and none was lost.
- AC-018-06 — Given the broker cannot be reached, when the relay runs, then the events stay unpublished and the tasks `pending`, a warning is logged without secrets, the relay keeps running, and when the broker is back they are published.
- AC-018-07 — Given a task that is no longer `pending` (for example cancelled) with an unpublished event, when the relay runs, then the event is marked published, nothing is sent to the broker and the task does not change.
- AC-018-08 — Given more events than `AION_OUTBOX_BATCH`, when the relay runs, then it takes at most that many per round and goes on at once with the rest, and a value of `AION_OUTBOX_POLL` and `AION_OUTBOX_BATCH` is honored.
- AC-018-09 — Given the role `scheduler` running, when it receives SIGTERM, then it stops taking events, finishes the round in progress and exits with code 0 within the grace period; and the roles `api`, `worker` and `gateway` do not run the relay.
- AC-018-10 — Given a failure of the database while saving a published event, when the relay runs, then the event stays unpublished and the task `pending` (nothing half-saved), and the next round publishes it.
- AC-018-11 — Given an event of another kind than `enqueue`, when the relay runs, then it is left as it is.

## Edge cases and errors

- An event is processed by one relay at a time; the others skip the rows that are locked.
- If the broker fails in the middle of a round, the events published before are saved and the rest
  wait for the next poll.
- A job that was published but whose transaction failed is sent again later; the broker answers
  that it already has it, and that counts as published (ADR-0099).
- A task type that the registry does not know cannot be published: the event is left, an error is
  logged with the task id, and the other events go on.
- The relay does not log payloads or addresses; it logs the task id, the queue and the new status.

## Non-functional notes

- Latency: a task is published within about one poll interval (200 ms by default).
- Consistency: the task, its audit entry and its event change together (NFR-006).
- Observability: the log has `task_id` and the queue of each published task; metrics come later.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-018-01 | FR-016, NFR-006 | `TestAC_018_01_PublishesASubmittedTask`, `TestDispatchPublishesTheJob`, `TestRestoreKeepsTheDataAndTheStateMachine` |
| AC-018-02 | FR-016 | `TestAC_018_02_QueueOfEachPriority`, `TestDispatchQueues` |
| AC-018-03 | FR-012 | `TestAC_018_03_ScheduledTask`, `TestDispatchScheduledTask` |
| AC-018-04 | NFR-006 | `TestAC_018_04_AlreadyInTheBroker`, `TestDispatchCountsAJobThatIsAlreadyThereAsPublished` |
| AC-018-05 | FR-016 | `TestAC_018_05_TwoRelays` |
| AC-018-06 | NFR-006 | `TestAC_018_06_BrokerDown`, `TestDispatchStopsWhenTheBrokerIsDown`, `TestRelayWaitsLongerAfterAnError`, `TestDispatchLeavesWhatCannotBePublished` |
| AC-018-07 | FR-016 | `TestAC_018_07_TaskNoLongerPending`, `TestDispatchSkipsATaskThatIsNoLongerPending` |
| AC-018-08 | FR-016 | `TestAC_018_08_Settings`, `TestDispatchAsksForAtMostTheLimit`, `TestRelayTakesBatchesAtOnce` |
| AC-018-09 | FR-016 | `TestAC_018_09_StopsOnSigterm`, `TestAC_018_09_OnlySchedulerRelays`, `TestRelayFinishesTheRound`, `TestRelayStopsAtOnceWhenIdle`, `TestRoundIsBoundedByTheGrace` |
| AC-018-10 | NFR-006 | `TestAC_018_10_DatabaseFailureLeavesNothingHalfSaved`, `TestDispatchSavesNothingHalfWay` |
| AC-018-11 | FR-016 | `TestAC_018_11_OtherKinds` |

## Open questions
- None.
