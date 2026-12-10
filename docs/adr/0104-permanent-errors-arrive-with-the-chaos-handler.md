# ADR-0104 — Handlers can signal a permanent error from spec 021
Status: Accepted
Date: 2026-12-10
## Context
The `fail_permanently` option of `chaos.run` (ADR-0087) needs a handler to say that retrying is of no
use. The roadmap planned permanent errors with the backoff, in spec 025.
## Decision
Spec 021 adds the permanent error of a handler (FR-021): the task becomes `failed`, the execution is
closed with `permanent_error` and the job is not delivered again. Spec 025 keeps the backoff with
full jitter.
## Alternatives considered
Treating `fail_permanently` as a retryable failure until spec 025.
## Consequences
Spec 025 has less to do.
