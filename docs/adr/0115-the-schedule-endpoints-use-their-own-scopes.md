# ADR-0115 — The schedule endpoints use their own scopes
Status: Accepted
Date: 2026-12-13
## Context
`docs/SPEC.md` §10.2 says that `/schedules` is for "viewer / admin" users, but users and roles arrive in
phase 5. Today only machine clients exist. A schedule submits tasks by itself, so who may create one
matters more than who may submit a task.
## Decision
Two new scopes: `schedules:read` for `GET /schedules` and `GET /schedules/{id}`, and `schedules:write` for
creating, changing, pausing, resuming and deleting. A client with `tasks:write` cannot create schedules.
When roles exist, `viewer` maps to `schedules:read` and `admin` to both.
## Alternatives considered
Reusing `tasks:read` and `tasks:write` (any client that submits tasks could make tasks appear for ever).
## Consequences
`api/openapi.yaml` and the table of scopes list them. A client created before this change has no access
to the schedules until it is given the scopes.
