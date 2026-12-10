# ADR-0101 — The worker waits for missing handlers, and PostgreSQL decides the attempts
Status: Accepted
Date: 2026-12-10
## Context
Spec 019 adds the `aion worker` role. The first handlers arrive in specs 021 to 023, the backoff and
permanent errors in spec 025, and events for the dashboard in spec 034. A worker can also receive a
type that it does not know during a rolling update. Asynq keeps its own retry counter, which can
differ from the `attempt_count` of the task.
## Decision
- A job whose type has no handler in the worker is not run and not failed: the task stays `queued`,
  the job is delivered again after 10 s, and neither the task nor the broker spends a retry.
- The task in PostgreSQL decides what happens to an attempt. The retry counter of the broker never
  ends a task that still has retries.
- Until spec 025 the delay between retries is the default of Asynq.
- Publishing `task.status_changed` to Redis is left to spec 034; spec 019 records executions and
  audit entries.
## Alternatives considered
Marking a task without handler as `failed`; moving the `chaos.run` handler into spec 019.
## Consequences
Between specs 019 and 021 the `chaos.run` tasks wait in their queue. A type that is never given a
handler waits for ever, with a warning in the log each time.
