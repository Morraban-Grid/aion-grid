# ADR-0088 — No injection analysis for the `app` packages
Status: Accepted
Date: 2026-12-05
## Context
Besides import rules, go-arch-lint has a "deep scan" that follows dependency injection. It reports
an adapter injected into an application service through a port, as `module.go` does, although that
is how the hexagonal layout of §7.4 is meant to be wired.
## Decision
`.go-arch-lint.yml` sets `deepScan: false` for the six `*-app` components only. Their import rules
do not change: `app` still cannot import adapters or vendor libraries.
## Alternatives considered
Turning the deep scan off everywhere; hiding the injection from the scan with a variable of the
port type; allowing `app` to depend on adapters.
## Consequences
The linter no longer reports what is injected into `app`. The other components are still scanned.
