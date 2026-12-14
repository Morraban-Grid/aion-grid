# ADR-0117 — The audit endpoint has its own scope
Status: Accepted
Date: 2026-12-13
## Context
`docs/SPEC.md` §10.2 says that `GET /audit` is for admins, but users and roles arrive in phase 5. Today only
machine clients exist. The audit log names who did what, so it must not be readable with the scopes that
submit tasks.
## Decision
One new scope, `audit:read`, for `GET /audit`. When roles exist, `admin` maps to it. The list is newest first
and uses the cursor pagination of ADR-0094, ordered by time and ID.
## Alternatives considered
Reusing `tasks:read` (any client that reads tasks could read who did what).
## Consequences
`api/openapi.yaml` and the table of scopes list the new scope. A client created before this change has no
access to the audit log until it is given the scope.
