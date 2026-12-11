# 021 — Plan

## Modules and layers touched

`execution` (domain, app, `module.go`), `tasks/app` (`Attempts`), `cmd/aion` (the handlers of the
worker) and `README.md`.

## Domain changes (entities, states, errors)

- `execution/domain`: `Permanent(err error) error` marks an error that retrying cannot fix, and
  `IsPermanent(err) bool` finds it, also when wrapped. A new ending, `EndRejected`.
- `tasks/domain`: no change; `FailPermanent` already exists.

## Ports (new/changed interfaces)

None. A handler signals a permanent error by returning `execution.Permanent(err)`.

## Application

- `execution/app.Runner`: a permanent error of the handler gives `EndRejected`.
- `tasks/app.Attempts`: `EndRejected` applies `FailPermanent` and closes the execution with
  `permanent_error`; the job is done.
- `execution/app.Chaos`: the handler of `chaos.run`. It reads the payload of ADR-0087 (a payload that
  cannot be read is a permanent error), sleeps `sleep_ms` (ending with the context unless
  `ignore_cancellation`), then panics, fails permanently or fails while the attempt number is not
  above `fail_times`, in that order. It succeeds with `{"slept_ms": n, "attempt": n}`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

The logs of the runner are enough; the handler logs nothing.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02, 04, 07 | unit tests of the handler, and `TestAC_021_xx_*` in `cmd/aion` |
| 05, 06 | unit tests of `Runner` and `Attempts`, and an integration test |
| 03, 08 | integration tests with a timeout of 1 s |
| 09 | integration test: submit through the API, run `scheduler` and `worker`, read the task and its executions |

The integration tests use the real handlers of `cmd/aion`, with short delays.

## Risks and rollback

- A `chaos.run` with `ignore_cancellation` and a long sleep leaves a goroutine behind in the worker
  until it ends (at most one hour). Spec 026 decides what else to do.
- Jobs that waited for a handler run as soon as the new worker starts.
- Rollback is reverting the pull request.
