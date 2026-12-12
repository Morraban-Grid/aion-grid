# 025 — Plan

## Modules and layers touched

`execution` only: domain (the backoff function), the Asynq adapter (the retry delay of the server)
and `cmd/aion` (the worker passes the two settings). `tasks` is not touched: its transitions
(`FailRetryable`, `FailPermanent`) already decide `retrying`, `dead` and `failed`.

## Domain changes (entities, states, errors)

`execution/domain.Backoff(base, ceiling time.Duration, retry int, fraction float64) time.Duration`
(file `backoff.go`, stdlib only). `retry` starts at 1.

- ceiling of the retry = `min(ceiling, base × 2^(retry-1))`, computed without overflow (the doubling
  stops when the value reaches the cap, and any shift above 62 is cut to the cap);
- result = `fraction × ceiling of the retry`, with `fraction` clamped to `[0, 1)`;
- zero or negative base, cap or retry gives 0.

No new states, no new errors.

## Ports (new/changed interfaces)

None. The random source is a `func() float64` option of the server, an adapter detail.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`execution/adapters/asynq/server.go`:

- `ServerOptions` gets `RetryBase`, `RetryCap` (durations) and `Jitter func() float64` (default
  `rand.Float64` of `math/rand/v2`). The existing fixed `RetryDelay` stays and wins when set; it is
  the knob of the integration tests that already use it.
- `process`: when the processor answers `VerdictRetry`, it reads the number of retries already made
  with `asynq.GetRetryCount(ctx)`, computes `Backoff(base, cap, retried+1, Jitter())`, logs it and
  returns an error that carries the wait (`retryAfter{wait}`, which wraps `errCounted`).
- `delay`: an error that carries a wait returns it; the other branches (`errRequeue` 0, the rest
  `WaitDelay`) do not change, which is AC-025-10. Without base and cap (both zero) it falls back to
  the Asynq default as before.

`cmd/aion/worker.go` passes `settings.RetryBase` and `settings.RetryCap` to the server options.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Configuration

`AION_RETRY_BASE` and `AION_RETRY_CAP` already exist (spec 004) with the defaults 2 s and 10 min.
`.env.example` and the README describe them as used by the worker now.

## Dependencies added (exact versions, license)

None (`math/rand/v2` is stdlib).

## Observability (metrics, logs, spans)

Info log `retry scheduled` with `task_id`, `worker_id` (from the logger), `attempt` (the attempt that
just failed: `retried + 1`) and `wait` (the delay chosen). No payload, no result, no error text.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02, 03 | table and property tests of `Backoff` in `execution/domain`: fixed fractions 0, 0.5, 0.999; doubling up to the cap; retry 1000 and `math.MaxInt` do not overflow; zero/negative inputs; fraction outside the range |
| 04 | unit test of the server with a fake processor answering `VerdictRetry` and a fixed `Jitter`: the delay function gets the computed wait; and an integration test with a real worker (`chaos.run` failing, small base and cap) checking the task is `retrying` and returns after at least the wait |
| 05 | unit test with the real random source over many retries: every wait is inside the ceiling of its retry and not all are equal |
| 06 | integration test (`chaos.run` with `fail_permanently`, retries left): one attempt, `failed`, `permanent_error`, no second delivery |
| 07, 08 | integration tests with `chaos.run` always failing: `max_retries 0` gives one attempt and `dead`; `max_retries 2` gives three attempts, three executions, `dead` |
| 09 | unit test of the log line with a capturing logger: fields present, payload absent |
| 10 | unit test of `delay`: requeue 0, wait `WaitDelay`, neither uses the backoff |

## Risks and rollback

- `GetRetryCount` counts Asynq retries, which only grow on counted failures (`IsFailure`), the same
  failures that spend a retry in the database. If both ever drift (for example a lost job), the
  only effect is a wait of a different size, never a lost or extra attempt.
- The log field `attempt` is derived from that count, so it can differ from `attempt_count` in the
  same rare case; the execution rows stay the source of truth.
- Asynq keeps the time of a retry in whole seconds, so a wait is cut down to the second: a delivery can
  come up to one second before the wait chosen. With the defaults (base 2 s) this changes nothing that
  matters, and the tests allow for it.
- Rollback is reverting the pull request: retries go back to the default delay of Asynq.
