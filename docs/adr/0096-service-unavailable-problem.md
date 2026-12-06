# ADR-0096 — Error kind `unavailable` and the problem `urn:aion:problem:unavailable` (503)
Status: Accepted
Date: 2026-12-06
## Context
Spec 014 has to answer something when the keys to verify a token cannot be had because Hydra does
not answer. Saying 401 would tell a client that its good token is bad; saying 500 hides a known
cause. The problem table of ADR-0082 has no row for it.
## Decision
`kernel.KindUnavailable` maps to 503 with the problem type `urn:aion:problem:unavailable`, title
"Service unavailable". It is used only when a dependency that the request needs is known to be
down. Details of the dependency are never shown. The request is never let through.
## Alternatives considered
401 (misleading), 500 (hides a cause that clients can retry).
## Consequences
Clients may retry a 503. The table of ADR-0082 grows by one row; `api/openapi.yaml` declares 503
on the protected operations.
