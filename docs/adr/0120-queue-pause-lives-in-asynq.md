# ADR-0120 — The pause of a queue is kept by Asynq in Redis
Status: Accepted
Date: 2026-12-14
## Context
FR-031 asks to pause and resume a queue. A worker has to stop taking tasks from it without being told one by
one, and the state has to survive the restart of a worker or of the API.
## Decision
The pause uses `Inspector.PauseQueue` and `UnpauseQueue` of Asynq. Asynq stores the flag in Redis and every
Asynq server stops fetching from a paused queue, in both runtimes. Enqueueing to a paused queue still works.
The call is idempotent. A successful call writes one audit entry (entity `queue`, entity id the name, action
`pause` or `resume`, states `active`/`paused`) after the change; if the entry cannot be written the answer is
500, the new state stays, and repeating the call writes the entry. Names are limited to the eight queues of
section 7.6.
## Alternatives considered
A table in PostgreSQL that every worker reads (more code, delay between the change and the effect, and Asynq
would not know about it).
## Consequences
If Redis loses its data, queues are active again. The state is not in PostgreSQL, so it is not in backups of
the database. The audit log is the record of who paused what.
