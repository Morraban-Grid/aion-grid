# ADR-0107 — A delayed task is released by the scheduler and by the worker
Status: Accepted
Date: 2026-12-11
## Context
A task with `process_at` in the future is published to the broker with that time and stored as
`scheduled` (spec 018). When the time comes the broker hands it to a worker, but nothing moves the
task to `queued`, and the worker leaves a `scheduled` task waiting (spec 019). So a delayed task never
runs.
## Decision
- The scheduler looks for `scheduled` tasks whose `process_at` has come, as often as it polls the
  outbox, and moves them to `queued` (action `release`, actor `scheduler`). It does not publish them
  again: the broker already holds them.
- The worker also accepts a `scheduled` task whose time has come: it releases it and starts the
  attempt in the same transaction (actor `worker`), so a delayed task runs even if the scheduler is
  stopped.
- A `scheduled` task whose time has not come waits in the worker without spending retries.
- Both ways use the same transition of the task and lock the row, so a task is released once.
## Alternatives considered
Only the worker (the status stays `scheduled` after its time until a worker takes it); only the
scheduler (a stopped scheduler blocks tasks that workers could run); a new setting for the check
interval (the outbox poll is enough).
## Consequences
A client sees `queued` within one poll of `process_at` when the scheduler runs. The audit log has the
release entry from whoever did it.
