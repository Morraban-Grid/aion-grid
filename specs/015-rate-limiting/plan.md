# 015 — Plan

## Modules and layers touched

`platform` (first rate limiting code: domain, ports, app, adapters, `module.go`), `cmd/aion`
(wiring), `api/openapi.yaml` and the generated code, `README.md`, `.env.example`. `tasks`,
`identity` and `shared/config` are not changed: the setting `AION_RATE_LIMIT_CLIENT` already exists
(ADR-0077) and `identity` already stores the principal in the request context.

## Domain changes (entities, states, errors)

- `platform/domain`: `Limit{Rate, Burst int}`; `Decision{Allowed bool, Limit, Remaining int,
  RetryAfter, Reset time.Duration}`. No state machine.
- `shared/kernel`: nothing new. `KindRateLimited` (429) already exists and `shared/api` maps it
  to `urn:aion:problem:rate_limited`.

## Ports (new/changed interfaces)

- `platform/ports`: `RateLimiter{Take(ctx, key string, limit Limit) (Decision, error)}`: takes one
  token from the bucket of `key`. An error means that the store could not be used.

## Application

- `platform/app`: `Limiter{store, limit, log}` with `Allow(ctx, client) Decision` and a flag that
  tells whether the decision is known. When the store returns an error, `Allow` logs a warning and
  answers "allowed, not known" (ADR-0097). No Redis code here.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `platform/adapters/redis`: `TokenBucket` implements `RateLimiter` with one Lua script run with
  `EVALSHA` (go-redis `Script`). Key `aion:ratelimit:<client_id>`, a hash with `tokens` and `ts`.
  The script reads the Redis clock (`TIME`), refills `elapsed × rate` capped at the burst,
  takes one token if there is at least one, stores the state and sets `PEXPIRE` to the time that a
  full refill takes plus one second. It returns allowed, remaining (whole tokens), and the
  milliseconds until one token is available and until the bucket is full. The Go side rounds
  those up to whole seconds, at least 1 for `Retry-After`.
- `platform/adapters/http`: gin middleware `RateLimit(limiter, clientOf, log)`. It reads the client
  with `clientOf(ctx)`; if there is none it lets the request go (`identity` has refused it before).
  It sets `RateLimit-Limit` (the burst), `RateLimit-Remaining` and `RateLimit-Reset` (seconds) on
  every answer when the decision is known, and when not allowed it answers 429 with
  `Retry-After` as a problem built with the shared problem writer, and aborts before the body or
  parameters are read. Logs the refusal at info with `client_id`; never the token.
- Order of middlewares: request id/logging (existing) → `identity` `Require` → `RateLimit` →
  `tasks` `ReadSubmission`. The middlewares are passed to `api.Register`, so `/healthz` and
  `/readyz` (outside `/api/v1`) are not limited.
- `platform/module.go`: `RateLimit(Settings{Rate, Burst}, Dependencies{Store, Logger, ClientOf})`
  returns the middleware, with the same shape as `identity.Module.Middleware`. `ClientOf` is given
  by `cmd/aion` (`identity.PrincipalFrom`), so `platform` does not import `identity`.
- `cmd/aion`: for role `api`, builds `redis.NewTokenBucket(broker)`, passes
  `settings.RateLimitClient`, and adds the middleware after `identityModule.Middleware`.

## Data changes (migrations)

None. Redis keys are described above; they expire by themselves.

## API / contract changes (openapi.yaml, proto)

- New response `TooManyRequests` (429, `Problem` body) with the headers `Retry-After`,
  `RateLimit-Limit`, `RateLimit-Remaining` and `RateLimit-Reset`, added before `default` on the
  five operations.
- The same three `RateLimit-*` headers are declared, not required, on the success answers of those
  operations (they are absent when Redis is down).
- The contract test runs Schemathesis with a limit high enough not to be the subject of the run;
  a 429 would be declared anyway.

## Build and CI

- `.go-arch-lint.yml`: `platform-adapters` already may use `api-contract`; the Redis adapter
  uses go-redis (vendor allowed there). No new rule is expected; if arch-lint asks for one it is
  recorded here.
- `make lint`, `make test`, `make test-integration`, `make check-generate` unchanged.
- `.env.example` already lists `AION_RATE_LIMIT_CLIENT`; the README gets a short section on the
  limit and its headers.

## Dependencies added (exact versions, license)

None. `github.com/redis/go-redis/v9` v9.24.1 (BSD-2-Clause) is already used and its scripts
are enough.

## Observability (metrics, logs, spans)

- Info log `rate limited` with `client_id` and `retry_after`; warn log `rate limiter unavailable`
  with the error when Redis fails. The metric `aion_rate_limited_total{client}` belongs to
  spec 038.

## Test plan (unit / integration / contract / E2E per AC)

Unit tests use a fake `RateLimiter` and a fake clock; bucket tests use the Redis container of the
integration suite (the same helper as the other integration tests).

- AC-015-01: `TestAC_015_01_Headers` (cmd/aion integration: headers on a normal answer, values
  match the burst and decrease).
- AC-015-02: `TestAC_015_02_OverTheLimit` (burst 2: the third request gets 429 with the problem
  and `Retry-After ≥ 1`; nothing stored for a limited submit).
- AC-015-03: `TestAC_015_03_Refill` (Redis adapter: rate 10, burst 2; empty the bucket, wait,
  accepted again; never more than the burst after a long wait).
- AC-015-04: `TestAC_015_04_ClientsAreSeparate` (two tokens, one limited, the other not).
- AC-015-05: `TestAC_015_05_SharedBetweenInstances` (two handlers on the same Redis count together).
- AC-015-06: `TestAC_015_06_RedisDown` (limiter on a closed port: accepted, warn in the log,
  no `RateLimit-*` headers), and `TestAllowFailsOpen` (app unit).
- AC-015-07: `TestAC_015_07_NoTokensForRefused` (401, 403 and health do not change the bucket).
- AC-015-08: `TestAC_015_08_BeforeBody` (huge or invalid body while limited gives 429).
- AC-015-09: `TestAC_015_09_Settings` (`AION_RATE_LIMIT_CLIENT=5:9` gives burst 9 in the headers).
- AC-015-10: `TestAC_011_09_Contract` (existing Schemathesis run) and a test that every
  operation of the contract declares 429 and the headers.
- Existing tests keep working: `settings()` in `cmd/aion` sets a high limit.
- Coverage of `platform/app` and `platform/domain` stays ≥ 80 % (planned ≥ 95 %).

## Risks and rollback

- Clock: the script uses the Redis `TIME`, so replicas with different clocks agree.
- Redis slow or down: a request waits at most 200 ms for the limiter, then passes. The API stays up without a limit (ADR-0097); it is logged on every request.
- A wrong Lua script would limit nothing or everything; the bucket tests cover empty, refill,
  burst cap and key expiry.
- Rollback: remove the middleware from `cmd/aion`; the keys expire by themselves.

## Commits

1. `docs: add plan and tasks for 015`
2. `test(platform): add rate limit tests`
3. `feat(platform): limit the requests of each client`
4. `feat(api): declare the 429 answer and wire the limit`
