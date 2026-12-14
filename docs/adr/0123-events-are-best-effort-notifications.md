# ADR-0123 — Events are best-effort notifications published after the commit
Status: Accepted
Date: 2026-12-14
## Context
The dashboard needs to know when a task, a worker or a queue changes (FR-043). PostgreSQL is the source of truth
and the outbox is the only way to reach the broker for work (constitution); an event is not work, it only tells
that something changed.
## Decision
Every process publishes events to the Redis pub/sub channel `aion:events`, as JSON `{type, at, data}`. Events are
notifications: they carry identifiers, statuses and times, never payloads, results or errors, and the client reads
the details through REST. They are published after the commit that caused them (a hook that runs when the outer
transaction commits), and a failure to publish is logged and never fails the operation; the event is lost.
`task.status_changed` is derived from the audit entry that each task transition already writes;
`worker.updated` is published when the status of a worker changes (not on every heartbeat, ADR-0114);
`queue.stats` is published by the scheduler role every `AION_EVENTS_QUEUE_POLL` (5 s) for the queues whose stats
changed, because a queue changes without any call of ours. The `running_count` of a worker is shown by the next
read of `GET /workers`, not by an event.
## Alternatives considered
Sending the events through the outbox (guaranteed delivery, but it adds writes and delay to every transition for a
notification that the client can recover by reading); publishing before the commit (a client could read the old
state); an event on every heartbeat (one event per worker every 10 s).
## Consequences
A client must read the state when it connects and after `stream.reset`. Two schedulers publish the same
`queue.stats`; clients tolerate repeats.
