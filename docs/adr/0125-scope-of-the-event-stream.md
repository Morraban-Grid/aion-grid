# ADR-0125 — The event stream has its own scope
Status: Accepted
Date: 2026-12-14
## Context
`docs/SPEC.md` §10.2 says that `GET /events` is for "any user", but users and roles arrive in phase 5. Today only
machine clients exist. The stream shows when tasks, queues and workers change, for every client.
## Decision
One new scope, `events:read`, for `GET /events`. When roles exist, `viewer` and `admin` both map to it.
## Alternatives considered
Accepting any of the read scopes (the stream mixes the data of three of them).
## Consequences
`api/openapi.yaml` and the table of scopes list it. A client created before this change has no access to the
stream until it is given the scope.
