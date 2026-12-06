# ADR-0086 — The registry starts with `chaos.run`; its endpoint is open until spec 014
Status: Accepted
Date: 2026-12-05
## Context
The design lists 5 task types but not the data of their payloads. It also asks for
`GET /api/v1/task-types` with the scope `tasks:read`, while token verification arrives in spec 014.
## Decision
- Spec 011 registers only `chaos.run`. Each other type is added, with its schema and values, by the
  spec that builds its handler (022, 023, 038, 039).
- Spec 011 serves `GET /api/v1/task-types` without authentication. Spec 014 must protect it.
## Alternatives considered
Declaring the 5 types now; adding the endpoint after spec 014.
## Consequences
Until spec 014 the endpoint is open to whoever reaches `aion api`, which listens on 127.0.0.1 by
default. It only shows type declarations, no task data.
