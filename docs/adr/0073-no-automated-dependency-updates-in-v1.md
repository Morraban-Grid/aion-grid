# ADR-0073 — No automated dependency updates in v1
Status: Accepted
Date: 2026-12-04
## Context
ADR-0064 chose Renovate for dependency updates and ADR-0072 chose to run it as the Mend GitHub App.
When installing it, the owner decided not to register with a third-party service. The project
works without it.
## Decision
Do not use Renovate. Dependencies are updated by hand. This replaces the Renovate part of ADR-0064;
SemVer and release-please stay.
## Alternatives considered
Installing the Renovate app; self-hosting Renovate with an access token.
## Consequences
No third party has access to the repository. Nobody is warned automatically about new versions or
security fixes, so versions have to be reviewed by hand. It can be added later through a new ADR.
