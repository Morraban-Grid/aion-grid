# ADR-0072 — Renovate runs as the GitHub App
Status: Superseded by ADR-0073
Date: 2026-12-04
## Context
ADR-0064 chooses Renovate but not how it runs.
## Decision
Use the free Renovate GitHub App, installed with access to this repository only.
## Alternatives considered
Self-hosting Renovate in a GitHub Actions workflow with an access token.
## Consequences
No token to create or rotate. A third-party service (Mend) gets access to read this repository and
propose changes to it.
