# ADR-0114 — The life of a worker row
Status: Accepted
Date: 2026-12-13
## Context
The table `workers` exists since migration 00001 with the statuses `active`, `draining`, `lost` and
`stopped`. Spec 029 has to fill it. The worker is the only one that knows when it starts, how many
attempts it runs and when it stops.
## Decision
- The `worker` role writes its own row in PostgreSQL, through the `execution` module. Its id is the id
  that its executions already carry as `worker_id`.
- On start, before it takes jobs, the row is inserted as `active` with the runtime `go`, the host name,
  the queues, the concurrency and `running_count` 0. A heartbeat every `AION_HEARTBEAT_INTERVAL` stores
  the time and the number of running attempts; a heartbeat that finds no row inserts it again.
- On stop the status is `draining` while the running attempts finish, and `stopped` with
  `running_count` 0 at the end. If the database cannot be reached the stop goes on and the problem is
  logged: the detector will mark the row `lost`.
- Heartbeats run in their own goroutine, so a busy handler cannot delay them, and a failed heartbeat
  never stops the worker.
- Times come from the `Clock` port; the detector and the workers rely on clocks that agree by far less
  than the 30 s of the limit.
## Alternatives considered
A heartbeat in Redis only (the registry would not survive a restart of Redis and `GET /workers` of spec
033 would need both); registration by the scheduler; a new id on every heartbeat.
## Consequences
No migration. The list of workers (spec 033) only reads the table.
