# ADR-0093 — Every client sees every task; queries are open until spec 014
Status: Accepted
Date: 2026-12-06
## Context
The design is single-tenant (ADR-0003) but gives each client its own credentials, and does not say
whether a client may read the tasks of another one. Token verification arrives in spec 014.
## Decision
Any caller with permission to read tasks sees all tasks, whatever client created them. Until spec
014 the query endpoints need no token, and spec 014 must protect them with `tasks:read`.
## Alternatives considered
Showing each client only its own tasks.
## Consequences
Until spec 014 whoever reaches `aion api`, which listens on 127.0.0.1 by default, can read every
task, payloads included. A rule per client can be added later with a filter on `client_id`.
