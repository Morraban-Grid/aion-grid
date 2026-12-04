# 006 — Plan

## Modules and layers touched

Only `internal/shared/`: `kernel`, `config` and `observability`.

## Domain changes (entities, states, errors)

Shared error model in `kernel`: `Kind`, `Error` (kind, client message, field errors, wrapped cause),
`FieldError` and `KindOf`. `Error()` includes the cause, for logs; `Message` is the part safe for
clients.

## Ports (new/changed interfaces)

In `kernel`:

- `Clock` (`Now`, always UTC) with `SystemClock`.
- `IDGenerator` (`NewID`) with `UUIDv7Generator`; `ID` is the standard library `uuid.UUID`.
- `kernel/kerneltest`: `Clock` that tests set and advance, and an `IDGenerator` that returns a
  given sequence.

## Packages

- `config.Load(lookup)` receives the lookup function (`os.LookupEnv` in the program), so that tests
  do not change the process environment. It returns every problem in a single error.
- `observability.NewLogger(writer, service, role, level)` returns a `*slog.Logger` writing JSON.
  It adds the correlation fields found in the context, always at the top level, also when the
  logger uses groups.
- The functions that put `trace_id`, `span_id`, `task_id` and `worker_id` into a context live in
  `kernel`, not in `observability`: the architecture rules let adapters use the kernel only.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Other files

`.env.example` gets the new value formats and `AION_LOG_LEVEL`. The check of spec 002
(`test_ac_002_06`) is updated to the same values; the defaults themselves do not change.

## Dependencies added (exact versions, license)

`github.com/stretchr/testify` v1.12.1 (MIT), used by tests only (§15). No runtime dependency.

## Observability (metrics, logs, spans)

This feature provides the logger. No metrics or spans.

## Test plan (unit / integration / contract / E2E per AC)

Go unit tests next to the code, run by `make test`.

| AC | Test |
|---|---|
| AC-006-01 | `TestAC_006_01_Defaults` (also: `.env.example` documents these same defaults) |
| AC-006-02 | `TestAC_006_02_Overrides` |
| AC-006-03 | `TestAC_006_03_InvalidValues` |
| AC-006-04 | `TestAC_006_04_JSONFields` |
| AC-006-05 | `TestAC_006_05_ContextFields` |
| AC-006-06 | `TestAC_006_06_RealClockAndIDs` |
| AC-006-07 | `TestAC_006_07_TestDoubles` |
| AC-006-08 | `TestAC_006_08_Errors` |
| AC-006-09 | `TestAC_006_09_KernelImports`, plus `make lint-arch` |

The coverage gate (80% on `domain/` and `app/`) does not apply yet: those packages are still empty.

## Commits

On branch `feat/006-shared-kernel`:

1. `docs: add spec, plan, tasks and ADR-0077 for 006`
2. `test(shared): add shared kernel tests`
3. `feat(shared): add configuration, logging, clock, ids and error model`

Commit 3 is the first `feat`: after the merge, release-please is expected to open the release
pull request for `0.1.0`. The owner decides when to merge it. Push and pull request are confirmed
with the owner.

## Risks and rollback

- The value formats are used by every later spec: changing them later needs an ADR.
- Rollback: revert the squash commit.
