# 026 — Plan

## Modules and layers touched

`execution` (domain: a new ending and a new outcome constant; app: the runner), `tasks` (app:
`Attempts.finish` closes the execution with the new outcome) and the tests of the worker. No change
to the `tasks` domain: `FailRetryable` already treats a timeout as a retryable failure (AC-010-06).

## Domain changes (entities, states, errors)

- `execution/domain.EndTimedOut` (new `EndingKind`): the attempt ran out of time.
- `execution/domain.OutcomeTimeout = "timeout"`, next to the other outcome constants; both are
  re-exported by `execution/module.go`.
- The state machine of the task is not touched.

## Ports (new/changed interfaces)

None. `Attempts.Finish` already receives an `Ending`; it only learns one more kind.

## Application

- `execution/app.Runner`: `timedOut(timeout)` returns `Ending{Kind: EndTimedOut, Error: "the attempt exceeded its timeout of <d>"}`
  (still through `failed` for the text limits). The two places that decide a timeout (the handler
  returned after its context expired, and the runner gave up waiting) both use it. A handler error
  that is not caused by the deadline stays `EndFailed`; a stop of the worker stays `EndInterrupted`.
  The runner logs `attempt timed out` (warn) with `task_id`, `attempt` and `timeout`.
- `tasks/app.Attempts.finish`: a new case `EndTimedOut`: action `fail`, outcome `OutcomeTimeout`,
  transition `FailRetryable` with the same text, so the task is `retrying` or `dead` exactly as for
  any retryable failure, and the verdict is the same (`NextRetry` while retries are left).

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None. The table `executions` already accepts `timeout` in its check constraint, and the API already
has `ExecutionOutcome` `timeout`.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None; the value `timeout` of the outcome already exists in `openapi.yaml`.

## Configuration

None. The defaults and maximums of each type stay in their registry.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

Warn log `attempt timed out` with `task_id`, `worker_id` (from the logger), `attempt` and `timeout`.
No payload, no result. The audit entry keeps the action `fail`, actor `worker`.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01 | unit tests of `Runner` (handler that waits for its context, handler that returns the context error) and of `Attempts` (ending `EndTimedOut` closes the execution with `timeout`); integration test with `chaos.run` and a `sleep_ms` above the timeout |
| 02 | `Attempts` unit tests with retries left (`retrying`, `NextRetry`) and none left (`dead`, `NextDone`); integration test: executions `1:timeout 2:timeout`, task `dead` with `max_retries 1` |
| 03 | integration test with `chaos.run` and `ignore_cancellation`: `timeout`, and a second job runs afterwards |
| 04 | unit tests of the runner: error and panic before the deadline are `EndFailed`, a stop is `EndInterrupted`; integration test with `fail_times` still giving `retryable_error` |
| 05 | unit test of the runner with a capturing logger; the log check in the integration test |
| 06, 07 | unit tests of the registry and of submission over the three types (default, maximum, above the maximum, zero, negative, fractional) |
| 08 | the HTTP test of the list of types checks the default and maximum seconds of each |

Existing tests that expect `retryable_error` for a timeout (`TestRunnerTimeout`,
`TestAC_019_06_Timeout`, `TestAC_021_03_08_*`, the `Attempts` tests of timeouts) are updated to
`timeout`; that is the intended change of behaviour.

## Risks and rollback

- The outcome of old executions is not changed; a dashboard that counts `retryable_error` for slow
  tasks will see them as `timeout` from now on, which is the purpose.
- The choice between `EndTimedOut` and `EndFailed` depends on the order in the runner (deadline first),
  as today; a handler that returns its own error at the same instant as the deadline counts as a timeout.
- Rollback is reverting the pull request: timeouts go back to `retryable_error`.
