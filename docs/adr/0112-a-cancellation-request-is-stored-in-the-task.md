# ADR-0112 — A cancellation request is stored in the task
Status: Accepted
Date: 2026-12-12
## Context
The signal to a worker goes through Redis and can be lost: the worker may be restarting, or may
die before it reads it. PostgreSQL is the source of truth, and the broker is only reached through
the outbox (ADR-0011).
## Decision
- The tasks get a nullable `cancel_requested_at`. The request writes it, the audit entry
  `cancel_request` and an outbox event of kind `cancel`, all in one transaction. The relay of the
  scheduler takes the event: for a task that is not running it removes the job from its queue, and for
  a running one it tells the worker to cancel the handler.
- How an attempt of a task with a stored request ends:
  - the handler returns a result: the task is `succeeded` (the work was done);
  - it fails, panics, runs out of time or the worker stops: the task is `cancelled`, the execution is
    closed with the outcome `cancelled`, and no retry is spent;
  - a job of the task is delivered again before it ran (the worker was lost, or it requeued the
    task): the task is `cancelled` and nothing runs.
- A job that a worker takes while the removal is still waiting in the outbox does nothing, because
  the task is already `cancelled` (spec 019).
## Alternatives considered
Only the signal (it can be lost); always `cancelled` even after a result; forgetting the request
when the handler ignores it.
## Consequences
One migration adds the column. The worker has to read the stored request when an attempt ends.
