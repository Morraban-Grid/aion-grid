# ADR-0077 — Configuration formats and error kinds
Status: Accepted
Date: 2026-12-04
## Context
§12 lists the variables and their defaults but not how values are written. §14 does not say how the
log level is chosen, and no section lists the kinds of application errors.
## Decision
- Durations use the Go format (`200ms`, `10s`, `24h`); sizes are a whole number with `KiB` or `MiB`;
  queue weights are `critical,high,default,low`; the rate limit is `requests_per_second:burst`.
- `AION_LOG_LEVEL` is `debug`, `info` (default), `warn` or `error`.
- Error kinds: invalid input, unauthenticated, forbidden, not found, conflict, rate limited, internal.
## Alternatives considered
Free-text values such as `2 s`; two variables for the rate limit.
## Consequences
Values are checked strictly at start. A new error kind needs a change in the shared kernel.
