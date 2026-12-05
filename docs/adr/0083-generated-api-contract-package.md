# ADR-0083 — Where the generated API code lives
Status: Proposed
Date: 2026-12-05
## Context
The server code generated from `api/openapi.yaml` imports Gin and is needed by the HTTP adapters of
several modules. Section 7.5 does not foresee shared code that adapters import, apart from the
kernel.
## Decision
It is generated into `internal/shared/api`. Only module adapters and `cmd` may import it.
## Alternatives considered
One generated package per module from the same contract, which duplicates the shared types or needs
import mapping.
## Consequences
`.go-arch-lint.yml` gets one more component. `domain` and `app` still know nothing about HTTP.
