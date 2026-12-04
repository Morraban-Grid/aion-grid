# ADR-0071 — Releases start at 0.1.0
Status: Accepted
Date: 2026-12-04
## Context
ADR-0064 chooses SemVer and release-please, and spec 062 releases v1.0.0. The version numbers before
that were not decided.
## Decision
The first release is `0.1.0`. Versions stay below `1.0.0` until spec 062.
## Alternatives considered
Starting at `1.0.0`.
## Consequences
Early versions are clearly marked as unfinished. Spec 062 has to set `1.0.0` explicitly.
