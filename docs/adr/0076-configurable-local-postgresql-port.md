# ADR-0076 — Configurable local PostgreSQL port
Status: Accepted
Date: 2026-12-04
## Context
§17 assigns port 5432 to PostgreSQL. The owner's machine already runs a PostgreSQL server on that
port.
## Decision
The published port of the local PostgreSQL is set by `AION_DEV_POSTGRES_PORT`, 5432 by default.
The owner's machine uses 5433.
## Alternatives considered
Stopping the existing PostgreSQL server.
## Consequences
Both servers can run together. Later specs must read the port from configuration instead of
assuming 5432.
