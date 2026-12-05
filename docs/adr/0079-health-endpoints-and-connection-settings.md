# ADR-0079 — Health endpoints and connection settings
Status: Accepted
Date: 2026-12-04
## Context
FR-045 asks every role for `/healthz` and `/readyz`, but the design does not fix the ports of the
roles other than the API, the connection setting names, the checks or the response bodies.
## Decision
- `AION_HTTP_ADDR`, by default `127.0.0.1` with port 8080 (`api`), 8081 (`scheduler`), 8082
  (`worker`) or 8083 (`gateway`).
- Connections are set by `AION_DATABASE_URL` and `AION_REDIS_URL`, without defaults.
- Readiness checks PostgreSQL and Redis; a spec that adds a dependency to a role adds its check.
- Responses are `{"status": "ok" | "unavailable", "checks": {name: "ok" | "unreachable"}}`;
  `/healthz` has no `checks`. Status 200 or 503.
## Alternatives considered
One shared port; listening on all interfaces by default; error details in the response.
## Consequences
All roles can run together on one machine. Containers have to set `AION_HTTP_ADDR` to listen on
other interfaces.
