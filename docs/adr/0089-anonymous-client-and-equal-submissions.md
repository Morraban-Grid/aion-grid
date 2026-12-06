# ADR-0089 — Anonymous client until spec 014; what an equal submission is
Status: Accepted
Date: 2026-12-05
## Context
Every task records its client, and idempotency keys belong to a client, but token verification
arrives in spec 014. FR-004 also distinguishes the "same body" from a different one without saying
how bodies are compared.
## Decision
- Until spec 014, `POST /api/v1/tasks` has no authentication and every task belongs to the client
  `anonymous`. Spec 014 must protect the endpoint and use the client of the token.
- Two submissions are the same when their bodies are the same JSON values: spacing and the order
  of object fields do not matter. Numbers are compared as written (`1` and `1.0` differ), and
  leaving a field out differs from sending its default.
## Alternatives considered
Building authentication first; comparing the bytes of the body.
## Consequences
Until spec 014 whoever reaches `aion api`, which listens on 127.0.0.1 by default, can create tasks.
The stored hash is made from a normalised form of the body.
