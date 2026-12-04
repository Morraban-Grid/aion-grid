# 006 — Shared kernel

Status: In progress
Phase: 0 · Requirements: FR-001, NFR-009, NFR-010, NFR-011 · ADRs: ADR-0026, ADR-0034, ADR-0042, ADR-0077, ADR-0078

## Context and goal

Every module needs the same basic pieces: configuration, logs, time, identifiers and a way to
express errors. This feature provides them once, so that later specs do not each invent their own.

## Scope

In scope:

- `internal/shared/config`: loads the variables of §12 from the environment, with their defaults
  and validation, plus `AION_LOG_LEVEL`.
- `internal/shared/observability`: the `slog` JSON logger with the fields of §14.
- `internal/shared/kernel`: a `Clock` and an `IDGenerator` interface with their real
  implementations and controllable ones for tests; UUIDv7 identifiers; the error model.
- `.env.example` with the value formats below.
- The architecture linter skips `_test.go` files (ADR-0078).

Value formats:

| Kind | Format | Example |
|---|---|---|
| Duration | Go duration | `200ms`, `10s`, `5m`, `24h` |
| Size | whole number followed by `KiB` or `MiB` | `256KiB` |
| Queue weights | four positive integers: critical, high, default, low | `8,4,2,1` |
| Rate limit | `<requests per second>:<burst>` | `50:100` |
| Log level | `debug`, `info`, `warn` or `error`; default `info` | `info` |

Error kinds: invalid input (with a list of field errors), unauthenticated, forbidden, not found,
conflict, rate limited and internal.

Out of scope:

- Mapping errors to HTTP Problem Details (spec 009).
- Connection settings (database, Redis, Hydra, storage, mail): added by the specs that use them.
- Metrics and tracing (Phase 6). Trace identifiers are logged when present, but not created.
- Reading `.env` files in the program: only environment variables are read (§13).
- Using these pieces from `cmd/aion` (spec 007).

## User stories

- As the project owner, I want a wrong setting to be reported clearly at start, so that the program never runs with a surprising value.
- As Claude Code, I want controllable time and identifiers, so that tests are deterministic.

## Acceptance criteria

- AC-006-01 — Given no `AION_` variables, when the configuration is loaded, then every value has the default of §12.
- AC-006-02 — Given valid variables, when it is loaded, then they replace the defaults; an empty variable counts as unset.
- AC-006-03 — Given several invalid values, when it is loaded, then it fails with one error that names every wrong variable and the expected format.
- AC-006-04 — Given a logger for a service and role, when it writes, then each line is one JSON object with `time`, `level`, `msg`, `service` and `role`, and respects the log level.
- AC-006-05 — Given a context carrying `trace_id`, `span_id`, `task_id` or `worker_id`, when a line is logged with it, then those fields appear; absent ones are omitted.
- AC-006-06 — Given the real clock and ID generator, when used, then times are UTC and identifiers are UUIDv7, increasing in creation order.
- AC-006-07 — Given the test clock and ID generator, when used, then they return exactly the values set by the test.
- AC-006-08 — Given an error of any kind, when it is wrapped, then its kind, message, field errors and cause can still be recovered; an unknown error counts as internal.
- AC-006-09 — Given the shared kernel, when the architecture rules run, then it imports only the standard library.

## Edge cases and errors

- Values that are well formed but make no sense (zero or negative; retry cap below retry base) are invalid.
- The message of an internal error's cause is for logs; it is kept apart from the message meant for clients.
- Logging with a context without any of the fields works.
- Test implementations are safe to use from several goroutines.

## Non-functional notes

- No third-party runtime dependency.
- Security: configuration errors name the variable; secrets added later must never be printed.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-006-01 | §12 | `TestAC_006_01_Defaults` |
| AC-006-02 | §12 | `TestAC_006_02_Overrides` |
| AC-006-03 | §12 | `TestAC_006_03_InvalidValues` |
| AC-006-04 | §14 | `TestAC_006_04_JSONFields` |
| AC-006-05 | NFR-011 | `TestAC_006_05_ContextFields` |
| AC-006-06 | ADR-0034 | `TestAC_006_06_RealClockAndIDs` |
| AC-006-07 | NFR-010 | `TestAC_006_07_TestDoubles` |
| AC-006-08 | §10.1 | `TestAC_006_08_Errors` |
| AC-006-09 | NFR-009 | `TestAC_006_09_KernelImports` |

## Open questions

None.
