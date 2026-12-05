# ADR-0085 — Retrying from the DLQ restores all retries
Status: Accepted
Date: 2026-12-05
## Context
A task in `dead` has used all its retries. The design does not say how many it has after an admin
retries it.
## Decision
Retrying a `failed` or `dead` task sets `attempt_count` to 0, so it has all its retries again.
Earlier executions are kept.
## Alternatives considered
Granting a single extra attempt.
## Consequences
Attempt numbers cannot be derived from `attempt_count` alone, because executions of one task would
repeat numbers. Spec 019, which records executions, has to number them from the executions
already stored.
