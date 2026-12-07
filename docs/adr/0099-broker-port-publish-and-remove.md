# ADR-0099 — The Broker port publishes and removes; Asynq uses the Aion task id
Status: Accepted
Date: 2026-12-07
## Context
Spec 017 adds the Broker port of the `execution` module and its Asynq adapter. ARCHITECTURE 8.2 and
8.5 describe the outbox relay and the cancellation, and ARCHITECTURE 7.6 the queues. Stopping a task
that is running and the statistics of the queues belong to later specs.
## Decision
- The port has two operations: `Enqueue(job)` and `Remove(queue, task id)`. `Enqueue` returns
  `ErrAlreadyEnqueued` when the task is already in the broker, so that the relay can treat it as
  published. `Remove` is idempotent: a task that is not there is not an error; one that is running
  is left alone and `ErrActive` is returned.
- The id of a task in Asynq is the id of the task in Aion. A completed task is not kept in Redis
  (no retention): PostgreSQL is the source of truth.
- The payload that Asynq carries is a versioned JSON envelope with the payload of the task and the
  trace context, so that a worker of any runtime can read it.
- The queue of a job is `go.<priority>` or `py.<priority>`; the weights come from
  `AION_QUEUE_WEIGHTS`. The runtimes are values of the task type, so the Broker takes them as text
  and does not import the `tasks` module.
## Alternatives considered
Only `Enqueue`; the whole port at once with cancellation of running tasks and statistics; an id
chosen by Asynq with a table that maps it to the task.
## Consequences
The relay (spec 018) and the cancellation (later) use the same port. Asynq can be replaced behind it.
A task id that was completed and removed from Redis can be published again if its event is replayed.
