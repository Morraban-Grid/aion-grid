# ADR-0121 — The stats of a queue come from Asynq
Status: Accepted
Date: 2026-12-14
## Context
FR-032 asks for the depth per state, the throughput and the latency of each queue. PostgreSQL has the task
states, but counting a large table for every request is slow, and the dashboard asks often.
## Decision
`GET /queues` reads `Inspector.GetQueueInfo` of Asynq for each of the eight queues: depth is the counts of
pending, active, scheduled, retry and archived; throughput is the processed and failed counters of the day
(UTC); latency is the age of the oldest pending task. A queue that Asynq does not know has zeros. The numbers
are those of the broker, not of the tasks table.
## Alternatives considered
Counting the tasks table by state (it is the source of truth, but it costs a scan and it does not know the
state of the broker).
## Consequences
The stats can differ for a moment from the task states, as the outbox publishes in between. Asynq does not keep
a history, so there is none here either.
