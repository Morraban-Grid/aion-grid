# ADR-0069 — Runtime-prefixed queues (`go.*`, `py.*`)
Status: Accepted
Date: 2026-12-02
## Context
Asynq consumes by queue; runtimes must not steal each other's tasks
## Decision
Runtime-prefixed queues (`go.*`, `py.*`)
## Alternatives considered
Shared queues
## Consequences
Not recorded in the baseline.
