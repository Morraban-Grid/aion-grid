# ADR-0102 — The limits of the broker are a safety net above those of the task
Status: Accepted
Date: 2026-12-10
## Context
Asynq archives a failed job whose counter reached its maximum, even when the failure is declared as
not counting, and it abandons a handler when the timeout of the job passes. The worker (spec 019)
has to record every attempt itself (ADR-0101), so the broker must not act first.
## Decision
- A job is published with one retry more than the task allows, and with a timeout 30 s longer than
  that of the task.
- The worker applies the timeout of the task, read from PostgreSQL, and ends a job by acknowledging
  it when the task is finished.
- Only a failure that was recorded as `retrying` counts as a failure for Asynq.
## Alternatives considered
The same limits in the broker and in the task; a very large maximum that never applies.
## Consequences
The tests of specs 017 and 018 that read the maximum retries and the timeout of a job change. A job
whose worker never answers is taken back by the broker 30 s after the timeout of the task.
