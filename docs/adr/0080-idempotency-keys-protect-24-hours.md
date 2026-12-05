# ADR-0080 — Idempotency keys protect for 24 hours only
Status: Accepted
Date: 2026-12-04
## Context
The data model makes `(client_id, idempotency_key)` unique in `tasks`, where rows are kept for 30
days, while FR-004 protects a key for 24 hours. After the 24 hours the unique index would still
reject the key.
## Decision
`idempotency_keys`, with primary key `(client_id, key)`, is the only guard. `tasks.idempotency_key`
stays as information and is not unique. A key that has expired can be used again and creates a new
task.
## Alternatives considered
Keeping the unique index and rejecting a key while its task is stored.
## Consequences
This changes the `tasks` row of the data model (§9). Spec 012 has to replace an expired
`idempotency_keys` row.
