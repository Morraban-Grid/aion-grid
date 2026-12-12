# ADR-0108 — The backoff is computed by the worker from global settings
Status: Accepted
Date: 2026-12-11
## Context
FR-020 asks for exponential backoff with full jitter. The Asynq server already decides when a job
is delivered again after a retryable failure, and the settings `AION_RETRY_BASE` and
`AION_RETRY_CAP` exist but were not used.
## Decision
The worker computes the wait itself: `random(0, min(cap, base × 2^(n-1)))` for retry `n`, with the
random fraction injected so tests are deterministic. It is applied through the retry delay
function of the Asynq server, only to jobs that spend a retry. Base and cap are global; there is no
setting per type or per task, and no stored "next retry" time.
## Alternatives considered
- Store the next retry time in the task and let the scheduler requeue it: more state and a new
  column for no gain, since Asynq already keeps the job and its time in Redis.
- Per-type backoff: not asked by any requirement; can be added later.
## Consequences
The wait is not visible in the API; it appears only in the worker logs. A change of the settings
affects retries scheduled afterwards, not those already waiting.
