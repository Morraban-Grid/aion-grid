# ADR-0074 — Local secrets are generated
Status: Accepted
Date: 2026-12-04
## Context
The local services need passwords and keys. ADR-0062 keeps them in a git-ignored `.env` but does
not say who creates the values.
## Decision
`make dev-deps` writes random values into `.env` for the secrets that are missing. Existing values
are never overwritten.
## Alternatives considered
The owner writing every value by hand.
## Consequences
A new clone starts without manual steps and no default password exists. Deleting `.env` while
keeping the data volumes locks the services out of their data until `make dev-deps-reset`.
