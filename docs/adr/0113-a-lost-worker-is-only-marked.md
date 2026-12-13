# ADR-0113 — A lost worker is only marked, and it can come back
Status: Accepted
Date: 2026-12-13
## Context
FR-029 says that a worker that misses 3 heartbeats is marked `lost` and its running tasks go back to the
queue. For Go workers the second part already exists: when the lease of a job expires Asynq delivers it
again, and `Attempts.begin` closes the open execution as `lost` and requeues the task without spending a
retry (spec 019, ARCHITECTURE 8.6). A second mechanism in the detector would race with it.
## Decision
- The detector of the scheduler only changes `workers.status` to `lost` (and logs it) for the workers
  that are `active` or `draining` and whose last heartbeat is older than `heartbeat interval × misses`.
  It does not read or change any task or execution.
- A heartbeat of a `lost` worker makes it `active` again (a network cut is not a death) and is logged. A
  `stopped` worker never comes back.
- The workers that are `lost` or `stopped` with a last heartbeat older than 24 h
  (`AION_WORKER_RETENTION`) are deleted by the same loop, because every restart is a new worker.
## Alternatives considered
Closing the open executions of the lost worker at detection (the task would stay `running` without an
open execution until Asynq delivers it again); keeping `lost` for good; keeping the rows forever.
## Consequences
The time to recover a task is the one of Asynq (lease of 30 s and a recoverer that runs every minute),
not of the detector. NFR-005 is measured by the chaos tests of Phase 7, not by this spec.
