# ADR-0122 — The queue and worker endpoints use their own scopes
Status: Accepted
Date: 2026-12-14
## Context
`docs/SPEC.md` §10.2 says that `/queues` and `/workers` are for "admin / viewer" users, but users and roles
arrive in phase 5. Today only machine clients exist. Pausing a queue stops the work of every client.
## Decision
Three new scopes: `queues:read` for `GET /queues`, `queues:write` for pause and resume, and `workers:read` for
`GET /workers`. A client with `tasks:write` cannot pause a queue. When roles exist, `viewer` maps to the two
read scopes and `admin` to all three.
## Alternatives considered
Reusing `tasks:read` and `tasks:write` (any client that submits tasks could stop all the others).
## Consequences
`api/openapi.yaml` and the table of scopes list them. A client created before this change has no access to
these routes until it is given the scopes.
