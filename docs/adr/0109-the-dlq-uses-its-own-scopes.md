# ADR-0109 — The DLQ endpoints use their own scopes
Status: Accepted
Date: 2026-12-12
## Context
`docs/SPEC.md` §10.2 says that `/dlq` is for "admin/viewer" users, but users and roles arrive in
phase 5. Today only machine clients exist, and they have the scopes `tasks:read` and `tasks:write`.
## Decision
Two new scopes: `dlq:read` for `GET /dlq` and `dlq:write` for `POST /dlq/retry` and
`POST /dlq/discard`. A client with `tasks:write` cannot touch the DLQ. When roles exist, `viewer`
maps to `dlq:read` and `admin` to both.
## Alternatives considered
Reusing `tasks:read` and `tasks:write` (any client that submits tasks could empty the DLQ); leaving
the endpoints open until phase 5.
## Consequences
The table of scopes of the module and `api/openapi.yaml` list the new scopes. A client created
before this change has no DLQ access until it is given the scopes.
