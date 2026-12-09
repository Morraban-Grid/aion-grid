# ADR-0100 — The outbox relay polls, publishes only `enqueue` events and tolerates repeats
Status: Accepted
Date: 2026-12-09
## Context
Spec 018 adds the outbox relay to `aion scheduler` (FR-016, ARCHITECTURE 8.2). The broker (spec 017)
cannot join a database transaction, so a crash can happen after a job is published and before the
event is marked.
## Decision
- The relay polls the outbox every `AION_OUTBOX_POLL` (200 ms) and takes up to `AION_OUTBOX_BATCH`
  (100) unpublished events in one transaction, oldest first, with `FOR UPDATE SKIP LOCKED`. It does
  not listen for notifications (LISTEN/NOTIFY can be added later without changing the rest).
- It handles only `enqueue` events. `cancel` events are left untouched until the cancellation spec.
- Publishing is at least once and harmless to repeat: the broker uses the task id, and
  `ErrAlreadyEnqueued` counts as published (ADR-0099).
- The change of state of the task (`pending` to `queued` or `scheduled`) and its audit entry are made
  by the `tasks` module, in the transaction of the event, so that the event, the task and the audit
  entry are saved together. If the broker cannot be reached the relay stops the batch, saves what was
  published before and tries again at the next poll.
- An event whose task is no longer `pending` (for example it was cancelled) is marked published and
  nothing is sent to the broker.
## Alternatives considered
LISTEN/NOTIFY from the start; handling `cancel` events now; one transaction per event; marking the
event first and publishing after.
## Consequences
A task leaves for the queue within about 200 ms. After a crash a job may be sent again, which the
broker ignores. Published events stay in the table until the retention work removes them.
